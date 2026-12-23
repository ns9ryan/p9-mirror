package softswiss

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"
	vss "oa.98ent.com/p9/game-connector/pkg/vendors/softswiss"

	"github.com/zeromicro/go-zero/core/logx"
)

// ---- Freespins / Freechips / Bonus Finish ----

const (
	kindFreespins = "freespins"
	kindFreechips = "freechips"
	kindBonus     = "bonus"
)

func FreespinsFinish(ctx context.Context, sc *svc.ServiceContext, req *types.SsIssueFinishReq) any {
	return finishPayout(ctx, sc, kindFreespins, req, req.IssueId)
}

func FreechipsFinish(ctx context.Context, sc *svc.ServiceContext, req *types.SsIssueFinishReq) any {
	return finishPayout(ctx, sc, kindFreechips, req, req.IssueId)
}

func BonusFinish(ctx context.Context, sc *svc.ServiceContext, req *types.SsIssueFinishReq) any {
	ref := req.IssueId
	if len(req.RoundId) > 0 { // Pragmatic Play games only
		ref = req.RoundId[0]
	}
	return finishPayout(ctx, sc, kindBonus, req, ref)
}

// finishPayout pays the winnings of a grant. The credit is keyed kind+"_"+issue_id, so a repeated finish
// replays the first result instead of paying twice. The player comes from the issue row (the call carries only
// the issue id), unless the call's payload names one.
func finishPayout(ctx context.Context, sc *svc.ServiceContext, kind string, req *types.SsIssueFinishReq, roundRef string) any {
	if _, e := verify(ctx, sc); e != nil {
		return e.out()
	}
	if req.IssueId == "" {
		return errInvalidRequest("issue_id is required.").out()
	}
	amount, err := strconv.ParseFloat(req.Amount, 64)
	if err != nil || amount < 0 {
		return errInvalidRequest("Invalid amount.").out()
	}
	issue, err := sc.SoftSwissIssues.Get(ctx, req.IssueId)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|softswiss] %s Finish: issue %s not found: %v", kind, req.IssueId, err)
		return errInternal().out()
	}
	userID := issue.UserID
	if req.Payload != "" {
		userID = req.Payload
	}
	c := newCB(sc, loginName(ctx, sc, userID))

	out, lerr := c.lock(ctx, func(ctx context.Context) any {
		b, e := c.balance(ctx)
		if e != nil {
			return e.out()
		}
		if amount == 0 { // the grant was played and won nothing
			return types.SsBalanceRes{Balance: amountString(b.Yuan)}
		}
		tx := types.SsBetWinTx{Id: kind + "_" + req.IssueId, Type: txWin, Amount: req.Amount}
		if o := c.known(ctx, tx.Id); o != nil { // a repeated finish
			return types.SsBalanceRes{Balance: amountString(resultFromOrder(o).Balance)}
		}
		if issue.Status == "finished" || issue.Status == "cancelled" {
			logx.WithContext(ctx).Infof("%s %s Finish: issue %s is already %s", c.tag(), kind, req.IssueId, issue.Status)
			return errInternal().out()
		}
		// ponytail: there is no game id in these calls; the kind stands in for it, so the catalog needs a
		// placeholder game with that key (as it does for "Promo").
		res, e := c.credit(ctx, round{gameID: kind, roundID: roundRef}, tx, b.Currency, nil)
		if e != nil {
			return e.out()
		}
		if err := sc.SoftSwissIssues.SetStatus(ctx, req.IssueId, "finished"); err != nil {
			logx.WithContext(ctx).Errorf("%s %s Finish: mark issue finished failed: %v", c.tag(), kind, err)
			return errInternal().out()
		}
		return types.SsBalanceRes{Balance: amountString(res.Balance)}
	})
	if lerr != nil {
		return lerr.out()
	}
	return out
}

// ---- Promo ----

// promoRound is the round context credit expects: a promo call has no game or round, so the event id stands in
// for the round.
func promoRound(eventID string) round { return round{gameID: promoGame, roundID: eventID} }

func PromoWin(ctx context.Context, sc *svc.ServiceContext, req *types.SsPromoWinReq) any {
	if _, e := verify(ctx, sc); e != nil {
		return e.out()
	}
	c := newCB(sc, loginName(ctx, sc, req.PlayerId))
	out, lerr := c.lock(ctx, func(ctx context.Context) any {
		tx := types.SsBetWinTx{Id: req.Id, Type: txWin, Amount: req.Amount}
		res, e := c.credit(ctx, promoRound(req.EventId), tx, req.Currency, nil)
		if e != nil {
			return e.out()
		}
		return types.SsPromoRes{
			Balance: amountString(res.Balance), Id: req.Id, IdCasino: res.IDCasino, ProcessedAt: stamp(res.At), BonusAmount: "0",
		}
	})
	if lerr != nil {
		return lerr.out()
	}
	return out
}

// PromoBet debits a promo bet (a tip) and settles it at once with no payout.
func PromoBet(ctx context.Context, sc *svc.ServiceContext, req *types.SsPromoBetReq) any {
	if _, e := verify(ctx, sc); e != nil {
		return e.out()
	}
	c := newCB(sc, loginName(ctx, sc, req.PlayerId))
	out, lerr := c.lock(ctx, func(ctx context.Context) any { return c.promoBet(ctx, req) })
	if lerr != nil {
		return lerr.out()
	}
	return out
}

func (c *cb) promoBet(ctx context.Context, req *types.SsPromoBetReq) any {
	amount := parseAmount(req.Amount)
	rd := promoRound(req.EventId)

	if o := c.known(ctx, req.Id); o != nil {
		bal, _ := c.currentBalance(ctx)
		return types.SsPromoRes{Balance: amountString(bal), Id: req.Id, IdCasino: o.IntTransId, ProcessedAt: stamp(time.Now()), BonusAmount: req.Amount}
	}
	if _, err := c.f.Bet(ctx, walletflow.BetIn{
		VenCode: vss.Code, Username: c.account, GameKey: promoGame, OrderKey: req.Id, RoundNo: req.EventId,
		Currency: req.Currency, Amount: amount,
	}); err != nil {
		logx.WithContext(ctx).Errorf("%s PromoBet create order failed txn=%s: %v", c.tag(), req.Id, err)
		c.fail(ctx, req.EventId, req.Id, req, "CreateOrder failed: "+err.Error())
		if walletflow.IsInsufficientBalance(err) {
			bal, _ := c.currentBalance(ctx)
			return errInsufficientFunds(bal).out()
		}
		return errInternal().out()
	}
	s, err := c.f.Settle(ctx, walletflow.SettleIn{
		VenCode: vss.Code, Username: c.account, GameKey: promoGame, OrderKey: req.Id, Currency: req.Currency, Payout: 0,
	})
	if err != nil {
		// ponytail: legacy answered 500 for an already settled order; it stays an error here, as nothing
		// recorded the bet and a retry must not pay it twice.
		logx.WithContext(ctx).Errorf("%s PromoBet settle failed txn=%s: %v", c.tag(), req.Id, err)
		c.fail(ctx, req.EventId, req.Id, req, "SettleOrder failed: "+err.Error())
		return errInternal().out()
	}
	if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{
		VenCode: vss.Code, Username: c.account, GameKey: promoGame, OrderKey: req.Id, Valid: amount,
	}); err != nil {
		logx.WithContext(ctx).Infof("%s PromoBet confirm valid failed (ignored) event=%s: %v", c.tag(), req.EventId, err)
	}

	now := time.Now()
	// Recorded as an open bet, as the legacy gateway did, so a PromoRollback finds it.
	o := c.info(req.Id, rd, s.Currency, txBet, orders.StatusOpen, now)
	o.Amount, o.BalanceNew, o.WalletLogId = money.FloorMinor(amount, 4), s.Minor, req.Id
	c.f.Orders().Save(ctx, o, req, types.SsBalanceRes{Balance: amountString(s.Yuan)}, "")
	return types.SsPromoRes{Balance: amountString(s.Yuan), Id: req.Id, IdCasino: o.IntTransId, ProcessedAt: stamp(now), BonusAmount: req.Amount}
}

// PromoPrize records a non-cash prize; no money moves.
func PromoPrize(ctx context.Context, sc *svc.ServiceContext, req *types.SsPromoPrizeReq) any {
	if _, e := verify(ctx, sc); e != nil {
		return e.out()
	}
	c := newCB(sc, loginName(ctx, sc, req.PlayerId))
	if o := c.known(ctx, req.Id); o != nil {
		return types.SsPromoPrizeRes{Id: req.Id, IdCasino: resultFromOrder(o).IDCasino, ProcessedAt: stamp(resultFromOrder(o).At)}
	}
	now := time.Now()
	o := c.info(req.Id, promoRound(req.EventId), "", "prize", orders.StatusSettled, now)
	rsp := types.SsPromoPrizeRes{Id: req.Id, IdCasino: o.IntTransId, ProcessedAt: stamp(now)}
	c.f.Orders().Save(ctx, o, req, rsp, "")
	return rsp
}

// PromoRollback undoes a promo bet.
func PromoRollback(ctx context.Context, sc *svc.ServiceContext, req *types.SsPromoRollbackReq) any {
	if _, e := verify(ctx, sc); e != nil {
		return e.out()
	}
	c := newCB(sc, loginName(ctx, sc, req.PlayerId))
	out, lerr := c.lock(ctx, func(ctx context.Context) any { return c.promoRollback(ctx, req) })
	if lerr != nil {
		return lerr.out()
	}
	return out
}

func (c *cb) promoRollback(ctx context.Context, req *types.SsPromoRollbackReq) any {
	key := "rollback_" + req.Id
	if o := c.known(ctx, key); o != nil {
		res := resultFromOrder(o)
		return types.SsPromoRes{Balance: amountString(res.Balance), Id: req.Id, IdCasino: res.IDCasino, ProcessedAt: stamp(res.At)}
	}
	b, e := c.balance(ctx)
	if e != nil {
		return e.out()
	}
	now := time.Now()
	sfid := c.sc.ID.String()
	balance := b.Yuan
	orig := c.known(ctx, req.OriginalId)

	if orig != nil && (orig.TransType == "prize" || orig.TransType == "settle") {
		return errInvalidRequest("Promo prizes and wins cannot be rolled back.").out()
	}
	switch {
	case orig == nil:
		// The bet has not arrived yet: leave a marker so a late bet is not debited.
		if err := c.sc.SoftSwiss.MarkRollback(ctx, c.account, req.OriginalId, rollbackMarkerTTL); err != nil {
			return errInternal().out()
		}
	case orig.Status == orders.StatusOpen:
		r, err := c.f.Cancel(ctx, walletflow.CancelIn{
			VenCode: vss.Code, Username: c.account, GameKey: promoGame, OrderKey: req.OriginalId, Currency: req.Currency,
			Refund: money.ToYuan(orig.Amount),
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s PromoRollback cancel failed original=%s: %v", c.tag(), req.OriginalId, err)
			return errInternal().out()
		}
		balance = r.Yuan
		o := *orig
		o.Status, o.TransType, o.BalanceNew = orders.StatusCancelled, "rollback", r.Minor
		c.f.Orders().Save(ctx, &o, req, types.SsBalanceRes{Balance: amountString(balance)}, "")
	}

	rec := c.info(key, promoRound(""), req.Currency, "rollback", orders.StatusCancelled, now)
	rec.OrderID, rec.BalanceNew, rec.IntTransId = req.Id, money.ToMinor(balance), sfid
	c.f.Orders().Save(ctx, rec, req, types.SsBalanceRes{Balance: amountString(balance)}, "")
	return types.SsPromoRes{Balance: amountString(balance), Id: req.Id, IdCasino: sfid, ProcessedAt: stamp(now)}
}

// ---- Issue / Cancel (platform -> SoftSwiss) ----

// forward sends the platform's signed request on to SoftSwiss, signed again, and returns what SoftSwiss
// answered: HTTP 200 with its body, or its error status and body. SoftSwiss reports a failure with a "meta"
// carrying an api_code.
func forward(ctx context.Context, sc *svc.ServiceContext, cfg vss.Config, path string, body []byte) (ok bool, out any, err error) {
	url := strings.TrimRight(cfg.BaseAPIURL, "/") + "/" + strings.TrimLeft(path, "/")
	status, raw, err := call.PostJSON(ctx, sc.HTTP, url, body, map[string]string{vss.SignHeader: vss.Sign(body, []byte(cfg.SecretKey))})
	if err != nil {
		return false, nil, err
	}
	var meta struct {
		Meta struct {
			APICode string `json:"api_code"`
		} `json:"meta"`
	}
	_ = json.Unmarshal(raw, &meta)
	if status >= 200 && status < 300 && meta.Meta.APICode == "" {
		return true, vendorhttp.Status{Code: http.StatusOK, Body: json.RawMessage(rawOrEmpty(raw))}, nil
	}
	if status < 400 || status > 599 {
		status = http.StatusBadRequest
	}
	return false, vendorhttp.Status{Code: status, Body: json.RawMessage(rawOrEmpty(raw))}, nil
}

func rawOrEmpty(raw []byte) []byte {
	if len(raw) == 0 {
		return []byte("{}")
	}
	return raw
}

// Issue asks SoftSwiss to grant free spins, free chips or a bonus, and remembers the grant. It is called by our
// platform, with the same signature SoftSwiss uses.
func Issue(ctx context.Context, sc *svc.ServiceContext, req *types.SsIssueReq) any {
	cfg, e := verify(ctx, sc)
	if e != nil {
		return e.out()
	}
	var path, kind string
	var qty int64
	switch {
	case req.ChipValue != "":
		path, kind, qty = cfg.IssueFreeChipsURL, kindFreechips, int64(req.ChipCount)
	case req.FreespinsQuantity != nil:
		path, kind, qty = cfg.IssueFreeSpinsURL, kindFreespins, int64(*req.FreespinsQuantity)
	case req.BonusType != "":
		path, kind = cfg.IssueBonusURL, kindBonus
	default:
		return errInvalidRequest("chip_value, freespins_quantity or bonus_type is required.").out()
	}
	// ponytail: legacy returned an empty 200 when any of the three issue URLs was unset, even for a kind that
	// does not use it; now only the one in use matters, and a missing one is an error.
	if cfg.BaseAPIURL == "" || path == "" {
		logx.WithContext(ctx).Errorf("[cb|softswiss] issue %s: base_api_url or its issue url is not configured", kind)
		return errInternal().out()
	}
	ok, out, err := forward(ctx, sc, cfg, path, vendorhttp.Body(ctx))
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|softswiss] issue %s request failed: %v", req.IssueId, err)
		return errInternal().out()
	}
	if !ok {
		return out
	}
	if err := sc.SoftSwissIssues.Save(ctx, vss.Issue{IssueID: req.IssueId, Type: kind, UserID: req.Player.Id, Quantity: qty, Status: "active"}); err != nil {
		logx.WithContext(ctx).Errorf("[cb|softswiss] issue %s saved at SoftSwiss but not here: %v", req.IssueId, err)
		return errInternal().out()
	}
	return out
}

// Cancel asks SoftSwiss to cancel a grant made by Issue.
func Cancel(ctx context.Context, sc *svc.ServiceContext, req *types.SsCancelReq) any {
	cfg, e := verify(ctx, sc)
	if e != nil {
		return e.out()
	}
	issue, err := sc.SoftSwissIssues.Get(ctx, req.IssueId)
	if err != nil {
		if !errors.Is(err, vss.ErrIssueNotFound) {
			logx.WithContext(ctx).Errorf("[cb|softswiss] cancel %s: read issue failed: %v", req.IssueId, err)
		}
		return errInternal().out()
	}
	var path string
	switch issue.Type {
	case kindFreechips:
		path = cfg.CancelFreeChipsURL
	case kindFreespins:
		path = cfg.CancelFreeSpinsURL
	case kindBonus:
		path = cfg.CancelBonusURL
	}
	if cfg.BaseAPIURL == "" || path == "" {
		logx.WithContext(ctx).Errorf("[cb|softswiss] cancel %s: base_api_url or the cancel url for %q is not configured", req.IssueId, issue.Type)
		return errInternal().out()
	}
	ok, out, err := forward(ctx, sc, cfg, path, vendorhttp.Body(ctx))
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|softswiss] cancel %s request failed: %v", req.IssueId, err)
		return errInternal().out()
	}
	if !ok {
		return out
	}
	if err := sc.SoftSwissIssues.SetStatus(ctx, req.IssueId, "cancelled"); err != nil {
		logx.WithContext(ctx).Errorf("[cb|softswiss] cancel %s: mark cancelled failed: %v", req.IssueId, err)
		return errInternal().out()
	}
	return out
}
