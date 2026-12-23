// Package relaxgaming holds the logic behind the Relax Gaming (DCS Brand API) wallet callbacks: login, getBalance, wager,
// cancelWager, appendWager, endWager, freeSpinResult and promoPayout, plus the health probe. Every answer is HTTP 200 with
// {code, msg, data}; data is {brand_uid, currency, balance} and the balance is floored to 2 decimals.
//
// A wager opens one wallet order under its wager_id (a tip is just another wager) and queues the bet for the sweeper. endWager,
// appendWager and freeSpinResult each add a payout to the bet; a bet can receive several (cascading wins, a jackpot and then
// the end), so each payout is cumulative: the payout booked so far is rolled back and the order is settled again with the
// running total. cancelWager type 1 refunds the stake (taking a payout back first), type 2 takes the endWager payout back.
// Every callback kind keeps its own idempotency record, because DCS may reuse one wager_id on wager and endWager; a repeat is
// answered 5043 with the balance the first answer left.
package relaxgaming

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vrg "oa.98ent.com/p9/game-connector/pkg/vendors/relaxgaming"

	"github.com/zeromicro/go-zero/core/logx"
)

// DCS response codes (DCS doc appendix 4.1).
const (
	codeSuccess      = 1000
	codeSystemErr    = 1001
	codeParamErr     = 5001
	codeInsufficient = 5003
	codePlayerAbsent = 5009 // the player account or token does not exist
	codeNotLoggedIn  = 5013 // the token does not belong to this player
	codeBadAmount    = 5016
	codeBetNotExist  = 5042
	codeBetDuplicate = 5043
)

const (
	// promoGameKey is the game key promoPayout credits are booked under (DCS sends no game id).
	promoGameKey = "promo"

	// The TransId prefixes of the order records of each callback kind. The bet itself is keyed by the bare wager_id.
	kindEnd       = vrg.KindEnd
	kindAppend    = "append"
	kindFreeSpin  = "fs"
	kindCancel    = vrg.KindCancel
	kindCancelEnd = "cancelend"
	kindPromo     = "promo"

	// DCS cancelWager.wager_type.
	wagerTypeCancelWager    = 1
	wagerTypeCancelEndWager = 2
)

type balanceData struct {
	BrandUID string  `json:"brand_uid"`
	Currency string  `json:"currency"`
	Balance  float64 `json:"balance"`
}

// resp is the envelope every Brand API endpoint returns.
type resp struct {
	Code int          `json:"code"`
	Msg  string       `json:"msg"`
	Data *balanceData `json:"data,omitempty"`
}

func respond(code int, msg, uid, ccy string, balance float64) any {
	return resp{Code: code, Msg: msg, Data: &balanceData{BrandUID: uid, Currency: ccy, Balance: money.FloorBal(balance, 2)}}
}

func fail(code int, msg string) any { return resp{Code: code, Msg: msg} }

var (
	// BadBody is what a body that is not JSON gets.
	BadBody   = fail(codeParamErr, "Request param error.")
	errSystem = fail(codeSystemErr, "System error.")
	errParam  = fail(codeParamErr, "Request param error.")
	errAmount = fail(codeBadAmount, "Incorrect amount.")
)

// refusal is an answer a step gives instead of moving money.
type refusal struct{ r any }

func (refusal) Error() string { return "refused" }

// errFailed is a failure the vendor answers with a system error (its failure row, if any, is already written).
var errFailed = errors.New("relaxgaming: call failed")

// answer is the reply of a call the Processor ended: a refusal carries its own, every other failure is a system error.
func answer(err error) any {
	var rf refusal
	if errors.As(err, &rf) {
		return rf.r
	}
	return errSystem
}

// shape gives an audit row Relax's form: the game in game_id, no game key, no balance before.
func shape(r *orders.Info, gameID string) { r.GameID, r.GameKey, r.Balance = gameID, "", 0 }

func tag(uid, key string) string { return "[cb|relaxgaming|u=" + uid + "|k=" + key + "]" }

// authorize checks brand_id and the sign of a call; it returns the answer to refuse with, or nil.
func authorize(ctx context.Context, sc *svc.ServiceContext, brandID, sign, parts string) any {
	cfg, err := vendorcfg.Load[vrg.Config](ctx, sc.VendorCfg, vrg.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|relaxgaming] config unavailable, request refused: %v", err)
		return fail(vrg.CodeBrandMissing, "Brand not exist.")
	}
	switch cfg.Verify(brandID, sign, parts) {
	case vrg.CodeBrandMissing:
		return fail(vrg.CodeBrandMissing, "Brand not exist.")
	case vrg.CodeSignErr:
		logx.WithContext(ctx).Infof("[cb|relaxgaming] sign mismatch")
		return fail(vrg.CodeSignErr, "Sign error.")
	}
	return nil
}

// checkToken validates a launch token against the player; it returns a DCS code (0 = ok).
func checkToken(ctx context.Context, sc *svc.ServiceContext, token, uid string) (int, string) {
	if token == "" {
		return codeParamErr, "Request param error."
	}
	sess, err := sc.RelaxTokens.Find(ctx, token)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s token lookup failed: %v", tag(uid, ""), err)
		return codeSystemErr, "System error."
	}
	if sess == nil {
		return codePlayerAbsent, "Player not exist."
	}
	if !strings.EqualFold(sess.PlayerID, uid) {
		return codeNotLoggedIn, "Not logged in."
	}
	return 0, ""
}

// failed records a failed wallet call in the audit table only, so the failure stays visible although no order was made.
func failed(ctx context.Context, sc *svc.ServiceContext, uid, roundID, transID string, req any, reason string) {
	sc.Flow.Orders().Failed(ctx, &orders.Info{UserID: uid, RoundID: roundID, TransId: transID, IntTransId: sc.ID.String(), CreateTime: time.Now()}, req, reason)
}

// replyWithLiveBalance answers code/msg with the current balance, or a system error if the balance cannot be read.
func replyWithLiveBalance(ctx context.Context, sc *svc.ServiceContext, code int, msg, uid, ccy string) any {
	bal, err := sc.Flow.BalanceOf(ctx, vrg.Code, uid, ccy)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s balance failed: %v", tag(uid, ""), err)
		return errSystem
	}
	return respond(code, msg, uid, ccy, bal.Yuan)
}

// duplicate answers an already processed callback with 5043 and the balance recorded then.
func duplicate(existing *orders.Info, uid, ccy string) any {
	return respond(codeBetDuplicate, "Bet record duplicate.", uid, ccy, money.ToYuan(existing.BalanceNew))
}

// ---- 3.1 login / 3.7 getBalance --------------------------------------------------------------------

// Login validates the launch token and answers the balance.
func Login(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxBalanceReq) any {
	return balanceFor(ctx, sc, req)
}

func GetBalance(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxBalanceReq) any {
	return balanceFor(ctx, sc, req)
}

func balanceFor(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxBalanceReq) any {
	if deny := authorize(ctx, sc, req.BrandId, req.Sign, req.BrandId+req.Token); deny != nil {
		return deny
	}
	uid := req.BrandUid
	if uid == "" || req.Currency == "" {
		return errParam
	}
	if code, msg := checkToken(ctx, sc, req.Token, uid); code != 0 {
		return fail(code, msg)
	}
	bal, err := sc.Flow.BalanceOf(ctx, vrg.Code, uid, req.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s balance failed: %v", tag(uid, ""), err)
		return errSystem
	}
	return respond(codeSuccess, "Success.", uid, req.Currency, bal.Yuan)
}

// ---- 3.2 wager -------------------------------------------------------------------------------------

// Wager debits a stake. One round_id can carry several wager_ids (and a tip is just another wager), so every wager_id is its
// own wallet order.
func Wager(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxWagerReq) any {
	if deny := authorize(ctx, sc, req.BrandId, req.Sign, req.BrandId+req.WagerId); deny != nil {
		return deny
	}
	uid, key := req.BrandUid, req.WagerId
	if uid == "" || key == "" || req.RoundId == "" || req.Currency == "" || req.GameId == 0 {
		return errParam
	}
	if req.Amount < 0 {
		return errAmount
	}
	if code, msg := checkToken(ctx, sc, req.Token, uid); code != 0 {
		return fail(code, msg)
	}
	gameKey := strconv.FormatInt(req.GameId, 10)
	e := callback.Event{Vendor: vrg.Code, Account: uid, Key: key, OrderKey: key, RoundID: req.RoundId, RoundNo: req.RoundId, GameKey: gameKey,
		Currency: req.Currency, Amount: money.ToMinor(req.Amount), Request: req, FastDuplicate: true, ReadBalance: true, FailRow: true}
	e.BeforeMoney = func(_ context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if money.ToMinor(bal.Yuan) < money.ToMinor(req.Amount) {
			return callback.Fill{}, refusal{respond(codeInsufficient, "Balance insufficient.", uid, req.Currency, bal.Yuan)}
		}
		return callback.Fill{}, nil
	}
	e.Audit = func(r *orders.Info, _ callback.Result) { shape(r, gameKey) }
	e.Response = func(res callback.Result) any {
		return respond(codeSuccess, "Success.", uid, req.Currency, res.After.Yuan)
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if err := sc.RelaxPending.Enqueue(ctx, vrg.PendingBet{
			PlayerID: uid, WagerID: key, RoundID: req.RoundId, GameID: gameKey, Currency: req.Currency, Stake: req.Amount,
		}); err != nil {
			logx.WithContext(ctx).Infof("%s wager enqueue pending failed: %v", tag(uid, key), err)
		}
	}
	res, err := sc.Callback.Bet(ctx, e)
	switch {
	case err != nil:
		return answer(err)
	case res.Duplicate:
		return duplicate(res.Row, uid, req.Currency)
	}
	return res.Body
}

// ---- 3.5 endWager / 3.4 appendWager / 3.6 freeSpinResult: each credits a payout to a bet ------------

// EndWager settles the bet and pays out.
func EndWager(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxEndWagerReq) any {
	if deny := authorize(ctx, sc, req.BrandId, req.Sign, req.BrandId+req.WagerId); deny != nil {
		return deny
	}
	return creditPayout(ctx, sc, payoutIn{
		kind: kindEnd, uid: req.BrandUid, currency: req.Currency, roundID: req.RoundId, wagerID: req.WagerId, amount: req.Amount, req: req,
	})
}

// AppendWager is a jackpot or prize-drop win. The doc says to pay it unless the same appendWager was already processed, so a
// missing bet is not an error: the win is booked on a zero-stake order.
func AppendWager(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxAppendWagerReq) any {
	if deny := authorize(ctx, sc, req.BrandId, req.Sign, req.BrandId+req.WagerId); deny != nil {
		return deny
	}
	return creditPayout(ctx, sc, payoutIn{
		kind: kindAppend, uid: req.BrandUid, currency: req.Currency, roundID: req.RoundId, wagerID: req.WagerId, amount: req.Amount,
		gameID: req.GameId, req: req,
	})
}

// FreeSpinResult is the payout of an operator-funded free-spin round. There is no stake, so a missing bet is booked on a
// zero-stake order.
func FreeSpinResult(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxFreeSpinResultReq) any {
	if deny := authorize(ctx, sc, req.BrandId, req.Sign, req.BrandId+req.WagerId); deny != nil {
		return deny
	}
	return creditPayout(ctx, sc, payoutIn{
		kind: kindFreeSpin, uid: req.BrandUid, currency: req.Currency, roundID: req.RoundId, wagerID: req.WagerId, amount: req.Amount,
		gameID: req.GameId, req: req,
	})
}

type payoutIn struct {
	kind     string
	uid      string
	currency string
	roundID  string
	wagerID  string
	amount   float64
	gameID   int64 // 0 for endWager, which carries no game_id (read back from the bet)
	req      any
}

// resolveBet finds the bet order a payout belongs to: first the bet whose wager_id matches (DCS reuses the wager_id on
// endWager), otherwise the round's first order.
func resolveBet(ctx context.Context, sc *svc.ServiceContext, uid, wagerID, roundID string) *orders.Info {
	if o, _ := sc.Flow.Orders().ByTransID(ctx, uid, wagerID); o != nil && o.TransType == "bet" {
		return o
	}
	if o, _ := sc.Flow.Orders().FirstByRoundID(ctx, uid, roundID); o != nil && o.TransType == "bet" {
		return o
	}
	return nil
}

func creditPayout(ctx context.Context, sc *svc.ServiceContext, in payoutIn) any {
	uid, wagerID := in.uid, in.wagerID
	if uid == "" || wagerID == "" || in.roundID == "" || in.currency == "" {
		return errParam
	}
	if in.amount < 0 {
		return errAmount
	}
	transID := in.kind + ":" + wagerID
	f := sc.Flow
	e := callback.Event{Vendor: vrg.Code, Account: uid, Key: transID, Request: in.req, FastDuplicate: true}
	res, err := sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		l := logx.WithContext(ctx)
		t := tag(uid, transID)
		bet := resolveBet(ctx, sc, uid, wagerID, in.roundID)
		if bet == nil {
			if in.kind == kindEnd {
				l.Infof("%s %s: no bet for round %s", t, in.kind, in.roundID)
				return callback.Result{}, refusal{replyWithLiveBalance(ctx, sc, codeBetNotExist, "Bet record does not exist.", uid, in.currency)}
			}
			// a payout with no bet opens a zero-stake order to settle
			if in.gameID == 0 {
				l.Errorf("%s %s create order (zero-stake) failed: game_id missing", t, in.kind)
				failed(ctx, sc, uid, in.roundID, transID, in.req, "CreateOrder failed: game_id missing")
				return callback.Result{}, errFailed
			}
			anchorGame := strconv.FormatInt(in.gameID, 10)
			ae := callback.Event{Vendor: vrg.Code, Account: uid, Key: wagerID, OrderKey: wagerID, RoundID: in.roundID, RoundNo: in.roundID, GameKey: anchorGame,
				Currency: in.currency, Request: in.req, FailRow: true, FailKey: transID}
			ae.Audit = func(r *orders.Info, _ callback.Result) { shape(r, anchorGame) }
			anchor, err := tx.Bet(ctx, ae)
			if err != nil {
				return callback.Result{}, err
			}
			bet = anchor.Row
		}

		prior, _ := f.Orders().LastByOrderID(ctx, uid, bet.OrderID)
		if prior != nil && prior.Status == orders.StatusCancelled {
			l.Infof("%s %s: bet %s already cancelled", t, in.kind, bet.OrderID)
			return callback.Result{}, refusal{replyWithLiveBalance(ctx, sc, codeBetNotExist, "Bet record does not exist.", uid, in.currency)}
		}
		settled := prior != nil && prior.Status == orders.StatusSettled

		gameKey := bet.GameID
		if gameKey == "" && in.gameID != 0 {
			gameKey = strconv.FormatInt(in.gameID, 10)
		}
		if gameKey == "" {
			l.Errorf("%s %s: game id unknown for bet %s", t, in.kind, bet.OrderID)
			return callback.Result{}, errFailed
		}

		se := callback.Event{Vendor: vrg.Code, Account: uid, Key: transID, OrderKey: bet.OrderID, RoundID: in.roundID, GameKey: gameKey,
			Currency: in.currency, Request: in.req, FailRow: true}
		se.Audit = func(r *orders.Info, _ callback.Result) { shape(r, gameKey) }
		se.Response = func(res callback.Result) any {
			return respond(codeSuccess, "Success.", uid, in.currency, res.After.Yuan)
		}
		if settled && in.amount == 0 {
			// the payout so far stands: an acknowledgement, with a record but no wallet call
			se.Amount = prior.Amount
			se.BeforeMoney = func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
				return callback.Fill{Skip: true}, nil
			}
			se.Audit = func(r *orders.Info, _ callback.Result) { shape(r, gameKey); r.WalletLogId = "" }
			return tx.Settle(ctx, se)
		}
		var prev int64
		if settled {
			prev = prior.Amount
		}
		stake := bet.Amount
		se.Amount, se.Valid = prev+money.ToMinor(in.amount), &stake
		if settled { // an order settled already is settled again: the payout so far is taken back first
			se.BeforeMoney = func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
				return callback.Fill{Undo: &prev}, nil
			}
		}
		se.AfterMoney = func(ctx context.Context, _ callback.Event, res callback.Result) {
			if in.kind == kindEnd && res.ConfirmErr == nil { // a bet whose valid amount was not confirmed stays queued for the sweeper
				if err := sc.RelaxPending.Dequeue(ctx, uid, bet.OrderID); err != nil {
					l.Infof("%s dequeue pending failed: %v", t, err)
				}
			}
		}
		return tx.Settle(ctx, se)
	})
	switch {
	case err != nil:
		return answer(err)
	case res.Duplicate:
		return duplicate(res.Row, uid, in.currency)
	}
	return res.Body
}

// ---- 3.3 cancelWager -------------------------------------------------------------------------------

// CancelWager handles both kinds of cancel:
//   - wager_type 1 (cancelWager): refund the stake. If a payout was already booked it is rolled back first (cancelling a settled
//     order directly would leave the settle fields stale).
//   - wager_type 2 (cancelEndWager): take back the payout that endWager booked; the bet goes back to open.
//
// An unknown wager answers 5042 with the balance (per the doc, no late-cancel marker).
func CancelWager(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxCancelWagerReq) any {
	if deny := authorize(ctx, sc, req.BrandId, req.Sign, req.BrandId+req.WagerId); deny != nil {
		return deny
	}
	if req.BrandUid == "" || req.WagerId == "" || req.Currency == "" {
		return errParam
	}
	switch req.WagerType {
	case wagerTypeCancelWager:
		return cancelBet(ctx, sc, req)
	case wagerTypeCancelEndWager:
		return cancelPayout(ctx, sc, req)
	}
	return errParam
}

func cancelBet(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxCancelWagerReq) any {
	uid := req.BrandUid
	transID := kindCancel + ":" + req.WagerId
	f := sc.Flow
	e := callback.Event{Vendor: vrg.Code, Account: uid, Key: transID, Request: req, FastDuplicate: true}
	res, err := sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		t := tag(uid, transID)
		bet, _ := f.Orders().ByTransID(ctx, uid, req.WagerId)
		if bet == nil || bet.TransType != "bet" {
			logx.WithContext(ctx).Infof("%s cancelWager: wager not found", t)
			return callback.Result{}, refusal{replyWithLiveBalance(ctx, sc, codeBetNotExist, "Bet record does not exist.", uid, req.Currency)}
		}
		latest, _ := f.Orders().LastByOrderID(ctx, uid, bet.OrderID)
		if latest != nil && latest.Status == orders.StatusCancelled {
			return callback.Result{}, refusal{replyWithLiveBalance(ctx, sc, codeBetDuplicate, "Bet record duplicate.", uid, req.Currency)}
		}
		zero := int64(0)
		ce := callback.Event{Vendor: vrg.Code, Account: uid, Key: transID, OrderKey: bet.OrderID, RoundID: req.RoundId, GameKey: bet.GameID,
			Currency: req.Currency, Amount: bet.Amount, Valid: &zero, Request: req, FailRow: true}
		if latest != nil && latest.Status == orders.StatusSettled { // the payout is taken back before the stake is refunded
			prev := latest.Amount
			ce.BeforeMoney = func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
				return callback.Fill{Undo: &prev}, nil
			}
		}
		ce.Audit = func(r *orders.Info, _ callback.Result) { shape(r, bet.GameID); r.RoundID = bet.RoundID }
		ce.Response = func(res callback.Result) any {
			return respond(codeSuccess, "Success.", uid, req.Currency, res.After.Yuan)
		}
		ce.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
			if err := sc.RelaxPending.Dequeue(ctx, uid, bet.OrderID); err != nil {
				logx.WithContext(ctx).Infof("%s dequeue pending failed: %v", t, err)
			}
		}
		return tx.Cancel(ctx, ce)
	})
	switch {
	case err != nil:
		return answer(err)
	case res.Duplicate:
		return duplicate(res.Row, uid, req.Currency)
	}
	return res.Body
}

func cancelPayout(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxCancelWagerReq) any {
	uid := req.BrandUid
	transID := kindCancelEnd + ":" + req.WagerId
	endID := kindEnd + ":" + req.WagerId
	f := sc.Flow
	e := callback.Event{Vendor: vrg.Code, Account: uid, Key: transID, Request: req, FastDuplicate: true}
	res, err := sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		l := logx.WithContext(ctx)
		t := tag(uid, transID)
		var bet *orders.Info
		if rec, _ := f.Orders().ByTransID(ctx, uid, endID); rec != nil {
			bet, _ = f.Orders().ByTransID(ctx, uid, rec.OrderID)
		}
		if bet == nil {
			bet = resolveBet(ctx, sc, uid, req.WagerId, req.RoundId)
		}
		if bet == nil || bet.TransType != "bet" {
			l.Infof("%s cancelEndWager: no bet found", t)
			return callback.Result{}, refusal{replyWithLiveBalance(ctx, sc, codeBetNotExist, "Bet record does not exist.", uid, req.Currency)}
		}
		latest, _ := f.Orders().LastByOrderID(ctx, uid, bet.OrderID)
		if latest == nil || latest.Status != orders.StatusSettled {
			l.Infof("%s cancelEndWager: bet %s has no booked payout", t, bet.OrderID)
			return callback.Result{}, refusal{replyWithLiveBalance(ctx, sc, codeBetNotExist, "Bet record does not exist.", uid, req.Currency)}
		}
		re := callback.Event{Vendor: vrg.Code, Account: uid, Key: transID, OrderKey: bet.OrderID, RoundID: req.RoundId, GameKey: bet.GameID,
			Currency: req.Currency, Amount: latest.Amount, Request: req, FailRow: true}
		// the order goes back to unsettled: the row has no amount and stays open
		re.Audit = func(r *orders.Info, _ callback.Result) {
			shape(r, bet.GameID)
			r.RoundID, r.Amount, r.Status = bet.RoundID, 0, orders.StatusOpen
		}
		re.Response = func(res callback.Result) any {
			return respond(codeSuccess, "Success.", uid, req.Currency, res.After.Yuan)
		}
		re.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
			if err := sc.RelaxPending.Dequeue(ctx, uid, bet.OrderID); err != nil {
				l.Infof("%s dequeue pending failed: %v", t, err)
			}
		}
		return tx.Rollback(ctx, re)
	})
	switch {
	case err != nil:
		return answer(err)
	case res.Duplicate:
		return duplicate(res.Row, uid, req.Currency)
	}
	return res.Body
}

// ---- 3.8 promoPayout -------------------------------------------------------------------------------

// PromoPayout credits a provider promotion bonus. It is idempotent on promotion_id + trans_id. There is no bet or game, so it
// is booked as a direct credit against the fixed promoGameKey.
func PromoPayout(ctx context.Context, sc *svc.ServiceContext, req *types.RelaxPromoPayoutReq) any {
	if deny := authorize(ctx, sc, req.BrandId, req.Sign, req.BrandId+req.PromotionId+req.TransId); deny != nil {
		return deny
	}
	uid := req.BrandUid
	if uid == "" || req.PromotionId == "" || req.TransId == "" || req.Currency == "" {
		return errParam
	}
	if req.Amount < 0 {
		return errAmount
	}
	transID := kindPromo + ":" + req.PromotionId + ":" + req.TransId
	e := callback.Event{Vendor: vrg.Code, Account: uid, Key: transID, OrderKey: transID, RoundID: req.PromotionId, RoundNo: req.PromotionId, GameKey: promoGameKey,
		Currency: req.Currency, Amount: money.ToMinor(req.Amount), Request: req, FastDuplicate: true, FailRow: true}
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		if req.Amount == 0 { // nothing to credit: the balance is the answer
			return refusal{replyWithLiveBalance(ctx, sc, codeSuccess, "Success.", uid, req.Currency)}
		}
		return nil
	}
	e.Audit = func(r *orders.Info, _ callback.Result) { shape(r, promoGameKey); r.TransType = "credit" }
	e.Response = func(res callback.Result) any {
		return respond(codeSuccess, "Success.", uid, req.Currency, res.After.Yuan)
	}
	res, err := sc.Callback.Direct(ctx, e)
	switch {
	case err != nil:
		return answer(err)
	case res.Duplicate:
		return duplicate(res.Row, uid, req.Currency)
	}
	return res.Body
}

// ---- health ----------------------------------------------------------------------------------------

// Health is an unsigned liveness probe for the Brand API. It reports whether the vendor config is loaded and Redis (launch
// tokens, the pending queue) is reachable, and never exposes the api_key. It answers 200 when healthy, 503 otherwise.
func Health(ctx context.Context, sc *svc.ServiceContext) any {
	checks := map[string]string{"config": "ok", "redis": "ok"}
	if cfg, err := vendorcfg.Load[vrg.Config](ctx, sc.VendorCfg, vrg.Code); err != nil || cfg.BrandID == "" || cfg.ApiKey == "" {
		checks["config"] = "brand_id / api_key not configured"
	}
	if sc.Redis == nil || !sc.Redis.PingCtx(ctx) {
		logx.WithContext(ctx).Errorf("[cb|relaxgaming] health: redis ping failed")
		checks["redis"] = "unreachable"
	}
	status, code := "ok", http.StatusOK
	for _, v := range checks {
		if v != "ok" {
			status, code = "unhealthy", http.StatusServiceUnavailable
			break
		}
	}
	return vendorhttp.Status{Code: code, Body: map[string]any{"status": status, "vendor": vrg.Code, "checks": checks, "timestamp": time.Now().Unix()}}
}
