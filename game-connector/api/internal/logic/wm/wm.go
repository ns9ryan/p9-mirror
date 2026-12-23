// Package wm holds the logic behind WM's wallet callbacks.
//
// WM calls one endpoint with a "cmd" field. Every answer is HTTP 200: {"errorCode":0,"result":{...}} or
// {"errorCode":<n>,"errorMessage":".."}. Amounts are decimal yuan strings with 4 decimals; the orders kept
// for the duplicate check hold minor units (1e-4), a bet as a negative amount.
//
// A round is one payout: every bet placed in a round is added to the round's first bet (an "append"), and the
// round's single credit (code 1) settles that whole chain once.
package wm

import (
	"context"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vwm "oa.98ent.com/p9/game-connector/pkg/vendors/wm"

	"github.com/zeromicro/go-zero/core/logx"
)

// WM errorCode values.
const (
	errOK           = 0
	errFail         = 10001
	errInsufficient = 10805
	errUnsupported  = 900

	appendCategory = 1
)

type resp struct {
	ErrorCode    int    `json:"errorCode"`
	ErrorMessage string `json:"errorMessage,omitempty"`
	Result       any    `json:"result,omitempty"`
}

func ok(result any) resp { return resp{ErrorCode: errOK, Result: result} }
func fail(code int, msg string) resp {
	return resp{ErrorCode: code, ErrorMessage: msg}
}

// BadBody is what a body that cannot be read gets.
var BadBody = fail(errFail, "invalid request")

func nowStr() string { return time.Now().Format("2006-01-02 15:04:05") }

func yuan(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

type balanceResult struct {
	User         string `json:"user"`
	Money        string `json:"money"`
	ResponseDate string `json:"responseDate"`
}

type pointResult struct {
	Money        string `json:"money"`
	ResponseDate string `json:"responseDate"`
	Dealid       string `json:"dealid"`
	Cash         string `json:"cash"`
}

type rollbackResult struct {
	Money        string `json:"money"`
	Cash         string `json:"cash"`
	ResponseDate string `json:"responseDate"`
	Dealid       string `json:"dealid"`
}

// Gateway dispatches on cmd.
func Gateway(ctx context.Context, sc *svc.ServiceContext, req *types.WmReq) any {
	switch req.Cmd {
	case "CallBalance", "PointInout", "TimeoutBetReturn", "SendMemberReport":
	default:
		return fail(errUnsupported, "unsupported cmd")
	}
	cfg, err := vwm.LoadConfig(ctx, sc.VendorCfg)
	if err != nil || !vwm.SignatureOK(req.Signature, cfg.Signature) {
		logx.WithContext(ctx).Errorf("[cb|wm] %s refused: bad signature or no config (%v)", req.Cmd, err)
		return fail(errFail, "invalid request")
	}
	h := handler{sc: sc, f: sc.Flow, cfg: cfg, req: req}
	switch req.Cmd {
	case "CallBalance":
		return h.balance(ctx)
	case "PointInout":
		return h.pointInout(ctx)
	case "TimeoutBetReturn":
		return h.timeoutBetReturn(ctx)
	default: // SendMemberReport
		return h.memberReport(ctx)
	}
}

type handler struct {
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	cfg vwm.Config
	req *types.WmReq
}

func (h handler) tag() string {
	return "[cb|wm|u=" + h.req.User + "|k=" + h.req.Dealid + "]"
}

// failed leaves an audit row for a call that did not go through (the Redis list is not touched, so the
// call stays retryable).
func (h handler) failed(ctx context.Context, reason string) {
	h.f.Orders().Failed(ctx, &orders.Info{
		IntTransId: h.sc.ID.String(), UserID: h.req.User, RoundID: h.req.Gameno, TransId: h.req.Dealid,
	}, h.req, reason)
}

// locked runs fn under the player's wallet lock; a lock failure answers errFail.
func (h handler) locked(ctx context.Context, fn func(ctx context.Context) any) any {
	userID := walletflow.ParseUsername(h.req.User)
	var out any
	if err := h.f.WithUser(ctx, userID, func(ctx context.Context) error { out = fn(ctx); return nil }); err != nil {
		logx.WithContext(ctx).Errorf("%s lock failed: %v", h.tag(), err)
		return fail(errFail, "lock failed")
	}
	return out
}

// ---- CallBalance ----------------------------------------------------------------------------------

func (h handler) balance(ctx context.Context) any {
	bal, err := h.f.BalanceOf(ctx, vwm.Code, h.req.User, h.cfg.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|wm|u=%s] balance failed: %v", h.req.User, err)
		return fail(errFail, "balance query failed")
	}
	return ok(balanceResult{User: h.req.User, Money: yuan(bal.Yuan), ResponseDate: nowStr()})
}

// ---- PointInout -----------------------------------------------------------------------------------

func (h handler) pointInout(ctx context.Context) any {
	r := h.req
	amount, err := strconv.ParseFloat(r.Money, 64)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s invalid money %q", h.tag(), r.Money)
		return fail(errFail, "invalid money")
	}
	// A repeated dealid gets the first answer back.
	if o, _ := h.f.Orders().ByTransID(ctx, r.User, r.Dealid); o != nil {
		return h.replay(o)
	}
	return h.locked(ctx, func(ctx context.Context) any {
		if o, _ := h.f.Orders().ByTransID(ctx, r.User, r.Dealid); o != nil {
			return h.replay(o)
		}
		before, err := h.f.BalanceOf(ctx, vwm.Code, r.User, h.cfg.Currency)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s balance failed: %v", h.tag(), err)
			return fail(errFail, "balance query failed")
		}
		code, _ := strconv.Atoi(r.Code)
		switch code {
		case 2: // debit / bet
			return h.bet(ctx, amount, before)
		case 0: // electronic game: one net settlement
			return h.direct(ctx, amount, before, true)
		case 1: // credit: settles the round
			return h.settle(ctx, amount, before)
		case 3, 4, 5: // recheck credit/debit, re-payout: money is already the final signed delta
			return h.direct(ctx, amount, before, false)
		default:
			logx.WithContext(ctx).Errorf("%s unsupported code %q", h.tag(), r.Code)
			return fail(errFail, "unsupported code")
		}
	})
}

func (h handler) replay(o *orders.Info) any {
	return ok(pointResult{Money: yuan(money.ToYuan(o.Amount)), ResponseDate: nowStr(), Dealid: h.req.Dealid, Cash: yuan(money.ToYuan(o.BalanceNew))})
}

// save records a completed operation in the order list and audit table.
func (h handler) save(ctx context.Context, o *orders.Info) {
	now := time.Now()
	o.TransId, o.RoundID, o.UserID, o.GameKey = h.req.Dealid, h.req.Gameno, h.req.User, h.req.Gtype
	o.Currency, o.CreateTime, o.UpdateTime = h.cfg.Currency, now, now
	o.IntTransId = h.sc.ID.String()
	h.f.Orders().Save(ctx, o, h.req, nil, "")
}

// bet is code 2. The first bet of a round opens an order; later bets of the same round are added to it.
func (h handler) bet(ctx context.Context, amount float64, before *walletflow.Balance) any {
	r, f := h.req, h.f
	stake := abs(amount)
	open, _ := f.Orders().OpenBets(ctx, r.User, r.Gameno)
	var (
		after  *walletflow.Balance
		err    error
		parent string
	)
	if len(open) > 0 {
		head := open[0]
		parent = head.IntTransId
		after, err = f.Append(ctx, walletflow.AppendIn{VenCode: vwm.Code, Username: r.User, GameKey: r.Gtype, OrderKey: head.TransId,
			RoundNo: r.Gameno, Currency: h.cfg.Currency, Category: appendCategory, Extra: stake})
	} else {
		after, err = f.Bet(ctx, walletflow.BetIn{VenCode: vwm.Code, Username: r.User, GameKey: r.Gtype, OrderKey: r.Dealid,
			RoundNo: r.Gameno, Currency: h.cfg.Currency, Amount: stake})
	}
	if err != nil {
		logx.WithContext(ctx).Errorf("%s bet failed: %v", h.tag(), err)
		h.failed(ctx, "bet failed: "+err.Error())
		return fail(errInsufficient, "insufficient balance")
	}
	h.save(ctx, &orders.Info{
		OrderID: r.Dealid, Amount: money.ToMinor(-stake), TransType: "bet", Balance: before.Minor, BalanceNew: after.Minor,
		Status: orders.StatusOpen, LastIntTransId: parent, WalletLogId: strconv.FormatInt(after.OrderID, 10),
	})
	// If WM never sends the credit, the sweeper settles the round from WM's report.
	if err := h.sc.WM.Settle.Enqueue(ctx, r.User, r.Dealid); err != nil {
		logx.WithContext(ctx).Errorf("%s queueing for the settle sweeper failed: %v", h.tag(), err)
	}
	return ok(pointResult{Money: yuan(-stake), ResponseDate: nowStr(), Dealid: r.Dealid, Cash: yuan(after.Yuan)})
}

// direct is code 0 (settle:true, its turnover is confirmed) and codes 3, 4, 5: money moves with no bet to
// settle against.
func (h handler) direct(ctx context.Context, amount float64, before *walletflow.Balance, settle bool) any {
	r, f := h.req, h.f
	after, err := f.Direct(ctx, walletflow.DirectIn{VenCode: vwm.Code, Username: r.User, GameKey: r.Gtype, OrderKey: r.Dealid,
		RoundNo: r.Gameno, Currency: h.cfg.Currency, Amount: amount})
	if err != nil {
		logx.WithContext(ctx).Errorf("%s direct credit failed: %v", h.tag(), err)
		h.failed(ctx, "DirectCredit failed: "+err.Error())
		return fail(errFail, "settle failed")
	}
	if settle {
		// A net settlement carries no stake, so its own size stands in for the valid turnover.
		if err := f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vwm.Code, Username: r.User, GameKey: r.Gtype, OrderKey: r.Dealid, Valid: abs(amount)}); err != nil {
			logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", h.tag(), err)
		}
	}
	h.save(ctx, &orders.Info{
		OrderID: r.Dealid, Amount: money.ToMinor(amount), TransType: "settle", Balance: before.Minor, BalanceNew: after.Minor,
		Status: orders.StatusSettled, WalletLogId: strconv.FormatInt(after.OrderID, 10),
	})
	return ok(pointResult{Money: yuan(amount), ResponseDate: nowStr(), Dealid: r.Dealid, Cash: yuan(after.Yuan)})
}

// settle is code 1: pay the round's one credit against the round's bet (and the bets added to it).
func (h handler) settle(ctx context.Context, amount float64, before *walletflow.Balance) any {
	r, f := h.req, h.f
	head, legs := h.roundBet(ctx)
	if head == nil {
		logx.WithContext(ctx).Infof("%s no bet in round %s", h.tag(), r.Gameno)
		h.failed(ctx, "no matching bet order for round")
		return fail(errFail, "no matching bet")
	}
	// The wallet names the order by the bet's internal id; this settle has its own dealid, so give it the same id.
	if id := f.Orders().IntID(ctx, r.User, head.TransId); id > 0 {
		if err := f.Orders().SetIntID(ctx, r.User, r.Dealid, id); err != nil {
			logx.WithContext(ctx).Errorf("%s SetIntID failed: %v", h.tag(), err)
		}
	}
	after, err := f.Settle(ctx, walletflow.SettleIn{VenCode: vwm.Code, Username: r.User, GameKey: r.Gtype, OrderKey: r.Dealid, Currency: h.cfg.Currency, Payout: amount})
	if err != nil {
		logx.WithContext(ctx).Errorf("%s settle failed: %v", h.tag(), err)
		h.failed(ctx, "SettleOrder failed: "+err.Error())
		return fail(errFail, "settle failed")
	}
	h.save(ctx, &orders.Info{
		OrderID: head.TransId, Amount: money.ToMinor(amount), TransType: "settle", Balance: before.Minor, BalanceNew: after.Minor,
		Status: orders.StatusSettled, LastIntTransId: head.IntTransId, WalletLogId: strconv.FormatInt(after.OrderID, 10),
	})
	// The round is settled in full: its bets no longer wait for WM's credit, but the callback carried no valid
	// turnover, so they wait for that instead.
	for _, leg := range legs {
		if err := h.sc.WM.Settle.Dequeue(ctx, r.User, leg.TransId); err != nil {
			logx.WithContext(ctx).Errorf("%s leaving the settle queue failed: %v", h.tag(), err)
		}
		if err := h.sc.WM.ValidBet.Enqueue(ctx, r.User, leg.TransId); err != nil {
			logx.WithContext(ctx).Errorf("%s queueing for the valid-turnover sweeper failed: %v", h.tag(), err)
		}
	}
	return ok(pointResult{Money: yuan(amount), ResponseDate: nowStr(), Dealid: r.Dealid, Cash: yuan(after.Yuan)})
}

// roundBet is the round's bet to settle (the first one still open, else, for a credit sent twice, the round's
// earliest record) and every bet the credit closes with it: the open bets of the round, which all hang off the first.
func (h handler) roundBet(ctx context.Context) (head *orders.Info, legs []*orders.Info) {
	if open, _ := h.f.Orders().OpenBets(ctx, h.req.User, h.req.Gameno); len(open) > 0 {
		return open[0], open
	}
	o, _ := h.f.Orders().FirstByRoundID(ctx, h.req.User, h.req.Gameno)
	if o == nil {
		return nil, nil
	}
	return o, []*orders.Info{o}
}

// ---- TimeoutBetReturn -----------------------------------------------------------------------------

// timeoutBetReturn undoes a debit WM did not get an answer for.
func (h handler) timeoutBetReturn(ctx context.Context) any {
	r, f := h.req, h.f
	amount, err := strconv.ParseFloat(r.Money, 64)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s invalid money %q", h.tag(), r.Money)
		return fail(errFail, "invalid money")
	}
	// Per WM's rules a credit rollback is never honored: success means the payout is final, failure means
	// nothing was committed.
	if r.Code == "1" {
		logx.WithContext(ctx).Infof("%s code 1 rollback refused", h.tag())
		return fail(errFail, "settle rollback rejected")
	}
	returnID := r.Dealid + "_return"
	again := func(o *orders.Info) any {
		return ok(rollbackResult{Money: yuan(money.ToYuan(o.Amount)), Cash: yuan(money.ToYuan(o.BalanceNew)), ResponseDate: nowStr(), Dealid: r.Dealid})
	}
	if o, _ := f.Orders().ByTransID(ctx, r.User, returnID); o != nil {
		return again(o)
	}
	return h.locked(ctx, func(ctx context.Context) any {
		if o, _ := f.Orders().ByTransID(ctx, r.User, returnID); o != nil {
			return again(o)
		}
		orig, _ := f.Orders().ByTransID(ctx, r.User, r.Dealid)
		if orig == nil {
			logx.WithContext(ctx).Infof("%s unknown dealid", h.tag())
			return fail(errFail, "unknown dealid")
		}
		before, err := f.BalanceOf(ctx, vwm.Code, r.User, h.cfg.Currency)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s balance failed: %v", h.tag(), err)
			return fail(errFail, "balance query failed")
		}
		after, err := f.Cancel(ctx, walletflow.CancelIn{VenCode: vwm.Code, Username: r.User, GameKey: r.Gtype, OrderKey: r.Dealid,
			Currency: h.cfg.Currency, Refund: abs(amount)})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s cancel failed: %v", h.tag(), err)
			h.failed(ctx, "CancelOrder failed: "+err.Error())
			return fail(errFail, "rollback failed")
		}
		// The bet is cancelled, so WM will never credit it: stop waiting for that.
		if err := h.sc.WM.Settle.Dequeue(ctx, r.User, r.Dealid); err != nil {
			logx.WithContext(ctx).Errorf("%s leaving the settle queue failed: %v", h.tag(), err)
		}
		now := time.Now()
		f.Orders().Save(ctx, &orders.Info{
			TransId: returnID, OrderID: orig.TransId, RoundID: r.Gameno, UserID: r.User, Amount: money.ToMinor(amount), Currency: h.cfg.Currency,
			TransType: "cancel", GameKey: r.Gtype, Balance: before.Minor, BalanceNew: after.Minor, CreateTime: now, UpdateTime: now,
			Status: orders.StatusCancelled, IntTransId: h.sc.ID.String(), LastIntTransId: orig.IntTransId, WalletLogId: strconv.FormatInt(after.OrderID, 10),
		}, r, nil, "")
		return ok(rollbackResult{Money: yuan(amount), Cash: yuan(after.Yuan), ResponseDate: nowStr(), Dealid: r.Dealid})
	})
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// memberReport keeps the valid turnover WM pushes for each bet dealid; the sweeper confirms it once the round
// is settled. A row WM sends without a readable amount is skipped, the rest still count.
func (h handler) memberReport(ctx context.Context) any {
	for _, row := range h.req.Result {
		valid, err := strconv.ParseFloat(row.Validbet, 64)
		if err != nil {
			logx.WithContext(ctx).Infof("[cb|wm] SendMemberReport: bad validbet %q for bet %s", row.Validbet, row.BetId)
			continue
		}
		// A round with several bet legs gets the full valid turnover on each; the wallet caps each at its stake.
		for d := range strings.SplitSeq(row.BetWalletId, ",") {
			if d = strings.TrimSpace(d); d == "" {
				continue
			}
			if err := h.sc.WM.PutValid(ctx, d, valid); err != nil {
				logx.WithContext(ctx).Errorf("[cb|wm] storing the valid turnover of %s failed: %v", d, err)
			}
		}
	}
	return resp{ErrorCode: errOK}
}
