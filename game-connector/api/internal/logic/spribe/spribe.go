// Package spribe holds the logic behind Spribe's wallet callbacks (Games Integration API v1.10.1): auth, info, withdraw,
// deposit, rollback and playerNotificationCallback. Every answer is HTTP 200 {code, message, data}; the outcome is the code.
// Amounts are integers whose scale depends on the currency (fiat 1/1000, crypto 1e8). Every call is signed.
//
// A withdraw (a stake) opens an order under its provider_tx_id and joins the open-bet queue; a deposit settles the bet it
// names (a second payout takes the first back and settles with the sum), or, with no bet (a freebet, rain, promo or challenge
// prize), is paid as a zero-stake order; a rollback reverses a withdraw, taking its payout back first when it was paid. A
// repeated provider_tx_id is answered with code 409 and the amounts of its first answer.
package spribe

import (
	"context"
	"errors"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vsp "oa.98ent.com/p9/game-connector/pkg/vendors/spribe"

	"github.com/zeromicro/go-zero/core/logx"
)

// Spribe's response codes. The HTTP status is always 200.
const (
	codeOK            = 200
	codeTokenInvalid  = 401
	codeInsufficient  = 402
	codeNoRetry       = 405
	codeTxNotFound    = 408
	codeDuplicate     = 409
	codeInvalidSig    = 413
	codeInternalError = 500
)

type resp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type userData struct {
	UserId   string `json:"user_id"`
	Username string `json:"username"`
	Balance  int64  `json:"balance"`
	Currency string `json:"currency"`
}

type txData struct {
	UserId       string `json:"user_id"`
	OperatorTxId string `json:"operator_tx_id"`
	Provider     string `json:"provider"`
	ProviderTxId string `json:"provider_tx_id"`
	OldBalance   int64  `json:"old_balance"`
	NewBalance   int64  `json:"new_balance"`
	Currency     string `json:"currency"`
}

func reply(code int, msg string, data any) resp { return resp{Code: code, Message: msg, Data: data} }

// BadBody is what a body that is not JSON gets.
var BadBody any = reply(codeInternalError, "invalid request", nil)

// prelude checks the signature of the call; it returns the answer to send when the call is refused, or nil.
func prelude(ctx context.Context, sc *svc.ServiceContext) any {
	cfg, err := vendorcfg.Load[vsp.Config](ctx, sc.VendorCfg, vsp.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|spribe] config unavailable, request refused: %v", err)
		return reply(codeInvalidSig, "Invalid Client-Signature", nil)
	}
	if !cfg.Verify(vendorhttp.Header(ctx, "X-Spribe-Client-ID"), vendorhttp.Header(ctx, "X-Spribe-Client-TS"), vendorhttp.Header(ctx, "X-Spribe-Client-Signature"),
		vsp.URIFrom(ctx), vendorhttp.Body(ctx), time.Now()) {
		logx.WithContext(ctx).Infof("[cb|spribe] invalid signature uri=%s", vsp.URIFrom(ctx))
		return reply(codeInvalidSig, "Invalid Client-Signature", nil)
	}
	return nil
}

// env is one call being served.
type env struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
}

func newEnv(ctx context.Context, sc *svc.ServiceContext) *env {
	return &env{ctx: ctx, sc: sc, f: sc.Flow}
}

// replyDup answers a replayed provider_tx_id with the first answer's result (code 409); oldDelta turns the recorded balance
// after the transaction back into old_balance (old = new + oldDelta).
func replyDup(o *orders.Info, userID, provider, txID string, oldDelta int64) resp {
	nb := vsp.RecordToUnits(o.BalanceNew, o.Currency)
	return reply(codeDuplicate, "ok", txData{
		UserId: userID, OperatorTxId: o.IntTransId, Provider: provider, ProviderTxId: txID,
		OldBalance: nb + oldDelta, NewBalance: nb, Currency: o.Currency,
	})
}

func (e *env) balanceReply(playerID, ccy string) resp {
	bal, err := e.f.BalanceOf(e.ctx, vsp.Code, playerID, ccy)
	if err != nil {
		logx.WithContext(e.ctx).Errorf("[cb|spribe|u=%s] balance failed: %v", playerID, err)
		return reply(codeInternalError, "balance query failed", nil)
	}
	return reply(codeOK, "ok", userData{UserId: playerID, Username: playerID, Balance: vsp.ToUnits(bal.Yuan, bal.Currency), Currency: bal.Currency})
}

// Auth exchanges the launch token for the player and the balance.
func Auth(ctx context.Context, sc *svc.ServiceContext, req *types.SpribeAuthReq) any {
	if deny := prelude(ctx, sc); deny != nil {
		return deny
	}
	tok, _ := sc.SpribeTokens.Find(ctx, req.UserToken)
	if tok == nil {
		return reply(codeTokenInvalid, "User token is invalid", nil)
	}
	ccy := req.Currency
	if ccy == "" {
		ccy = tok.Currency
	}
	return newEnv(ctx, sc).balanceReply(tok.PlayerID, ccy)
}

// Info answers the player's balance. session_token is Spribe's own value and is not validated: the signed request already
// authenticates Spribe.
func Info(ctx context.Context, sc *svc.ServiceContext, req *types.SpribeInfoReq) any {
	if deny := prelude(ctx, sc); deny != nil {
		return deny
	}
	if req.UserId == "" {
		return reply(codeInternalError, "invalid request", nil)
	}
	return newEnv(ctx, sc).balanceReply(req.UserId, req.Currency)
}

// refusal is an answer decided before any money moves.
type refusal struct{ r resp }

func (r refusal) Error() string { return r.r.Message }

// answer turns an error from the Processor into the reply: a refusal as it was decided, the lock as a timeout, anything else
// (a failed wallet call, an unknown player) as failed.
func answer(err error, failed string) resp {
	var rf refusal
	switch {
	case errors.As(err, &rf):
		return rf.r
	case errors.Is(err, callback.ErrLock):
		return reply(codeInternalError, "lock timeout", nil)
	}
	return reply(codeInternalError, failed, nil)
}

// event is what every money call shares: the transaction is the record, the request is kept with its audit row.
func event(req *types.SpribeTxReq, orderKey, roundID, currency string, amount int64) callback.Event {
	return callback.Event{Vendor: vsp.Code, Account: req.UserId, Key: req.ProviderTxId, OrderKey: orderKey, RoundID: roundID, RoundNo: req.ActionId,
		GameKey: req.Game, Currency: currency, Amount: amount, Request: req, FailRow: true}
}

// Withdraw takes a stake.
func Withdraw(ctx context.Context, sc *svc.ServiceContext, req *types.SpribeTxReq) any {
	if deny := prelude(ctx, sc); deny != nil {
		return deny
	}
	if req.UserId == "" || req.ProviderTxId == "" {
		return reply(codeInternalError, "invalid request", nil)
	}
	if req.Amount < 0 {
		return reply(codeNoRetry, "invalid amount", nil)
	}
	tag := "[cb|spribe|u=" + req.UserId + "|k=" + req.ProviderTxId + "]"
	e := event(req, req.ProviderTxId, req.ActionId, req.Currency, money.ToMinor(vsp.FromUnits(req.Amount, req.Currency)))
	e.FastDuplicate, e.ReadBalance = true, true
	e.BeforeMoney = func(_ context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if vsp.ToUnits(bal.Yuan, req.Currency) < req.Amount {
			return callback.Fill{}, refusal{reply(codeInsufficient, "Insufficient fund", nil)}
		}
		return callback.Fill{}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.GameID, row.Currency, row.Balance = req.Game, res.After.Currency, 0
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if err := sc.SpribeQueue.Enqueue(ctx, req.UserId, req.ProviderTxId); err != nil {
			logx.WithContext(ctx).Errorf("%s withdraw queue bet failed: %v", tag, err)
		}
	}
	res, err := sc.Callback.Bet(ctx, e)
	switch {
	case err != nil:
		return answer(err, "withdraw failed")
	case res.Duplicate:
		return replyDup(res.Row, req.UserId, req.Provider, req.ProviderTxId, req.Amount)
	}
	newBal := vsp.ToUnits(res.After.Yuan, req.Currency)
	return reply(codeOK, "ok", txData{
		UserId: req.UserId, OperatorTxId: res.Row.IntTransId, Provider: req.Provider, ProviderTxId: req.ProviderTxId,
		OldBalance: newBal + req.Amount, NewBalance: newBal, Currency: res.After.Currency,
	})
}

// Deposit pays a win.
func Deposit(ctx context.Context, sc *svc.ServiceContext, req *types.SpribeTxReq) any {
	if deny := prelude(ctx, sc); deny != nil {
		return deny
	}
	if req.UserId == "" || req.ProviderTxId == "" {
		return reply(codeInternalError, "invalid request", nil)
	}
	if req.Amount < 0 {
		return reply(codeNoRetry, "invalid amount", nil)
	}
	tag := "[cb|spribe|u=" + req.UserId + "|k=" + req.ProviderTxId + "]"
	win := money.ToMinor(vsp.FromUnits(req.Amount, req.Currency))
	e := event(req, req.ProviderTxId, req.ActionId, req.Currency, win)
	e.FastDuplicate, e.NoBet = true, callback.NoBetZeroBet // no bet to settle against: the payout gets its own zero-stake order
	// the bet this deposit belongs to
	e.Find = func(ctx context.Context) *orders.Info {
		var bet *orders.Info
		if req.WithdrawProviderTxId != "" {
			bet, _ = sc.Flow.Orders().ByTransID(ctx, req.UserId, req.WithdrawProviderTxId)
		} else if req.Action == "bet" && req.ActionId != "" {
			bet, _ = sc.Flow.Orders().FirstByRoundID(ctx, req.UserId, req.ActionId)
		}
		return bet
	}
	e.BeforeMoney = func(ctx context.Context, e callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		if e.Bet == nil {
			return callback.Fill{}, nil
		}
		fill := callback.Fill{RoundID: e.Bet.RoundID}
		if latest, _ := sc.Flow.Orders().LastByOrderID(ctx, req.UserId, e.Bet.TransId); latest != nil && latest.Status == orders.StatusSettled {
			// paid already (the sweeper settled it at 0, or Spribe sent a second payout): take the first back, settle with the sum
			prev, total := latest.Amount, latest.Amount+win
			fill.Undo, fill.Amount = &prev, &total
		}
		return fill, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.GameID, row.Currency, row.Balance, row.LastIntTransId = "deposit", req.Game, res.After.Currency, 0, ""
	}
	e.AfterMoney = func(ctx context.Context, e callback.Event, res callback.Result) {
		l := logx.WithContext(ctx)
		stake := 0.0
		if res.Bet != nil {
			stake = money.ToYuan(res.Bet.Amount)
		}
		// confirm valid is write-once and may be set already after a sweeper settle, so a failure is only logged
		if err := sc.Flow.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vsp.Code, Username: req.UserId, GameKey: req.Game, OrderKey: e.OrderKey, Valid: stake}); err != nil {
			l.Infof("%s deposit confirm valid failed (ignored): %v", tag, err)
		}
		if res.Bet != nil {
			_ = sc.SpribeQueue.Dequeue(ctx, req.UserId, e.OrderKey)
		}
	}
	res, err := sc.Callback.Settle(ctx, e)
	switch {
	case err != nil:
		return answer(err, "deposit failed")
	case res.Duplicate:
		return replyDup(res.Row, req.UserId, req.Provider, req.ProviderTxId, -req.Amount)
	}
	newBal := vsp.ToUnits(res.After.Yuan, req.Currency)
	return reply(codeOK, "ok", txData{
		UserId: req.UserId, OperatorTxId: res.Row.IntTransId, Provider: req.Provider, ProviderTxId: req.ProviderTxId,
		OldBalance: newBal - req.Amount, NewBalance: newBal, Currency: res.After.Currency,
	})
}

// Rollback reverses a withdraw. A bet still open is only cancelled (the stake refunded); a bet already paid is un-settled
// first (even at payout 0), because cancelling a settled order leaves its settle fields stale. The sweeper's zero-payout
// settle also ends up here.
func Rollback(ctx context.Context, sc *svc.ServiceContext, req *types.SpribeRollbackReq) any {
	if deny := prelude(ctx, sc); deny != nil {
		return deny
	}
	if req.UserId == "" || req.ProviderTxId == "" {
		return reply(codeInternalError, "invalid request", nil)
	}
	tag := "[cb|spribe|u=" + req.UserId + "|k=" + req.ProviderTxId + "]"
	orig, _ := sc.Flow.Orders().ByTransID(ctx, req.UserId, req.RollbackProviderTxId)
	replay := func(ex *orders.Info) resp {
		return replyDup(ex, req.UserId, req.Provider, req.ProviderTxId, -vsp.RecordToUnits(ex.Amount, ex.Currency))
	}
	if ex, _ := sc.Flow.Orders().ByTransID(ctx, req.UserId, req.ProviderTxId); ex != nil {
		return replay(ex)
	}
	if orig == nil || orig.TransType != "bet" {
		// only rolling back a withdraw is supported; rolling back a deposit is not modelled
		logx.WithContext(ctx).Infof("%s rollback target %s not found as a bet", tag, req.RollbackProviderTxId)
		return reply(codeTxNotFound, "Transaction does not found", nil)
	}
	zero := int64(0)
	e := callback.Event{Vendor: vsp.Code, Account: req.UserId, Key: req.ProviderTxId, OrderKey: req.RollbackProviderTxId, RoundID: orig.RoundID,
		GameKey: req.Game, Currency: orig.Currency, Amount: orig.Amount, Request: req, FailRow: true, Valid: &zero}
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		if latest, _ := sc.Flow.Orders().LastByOrderID(ctx, req.UserId, req.RollbackProviderTxId); latest != nil && latest.Status == orders.StatusSettled {
			return callback.Fill{Undo: &latest.Amount, UndoStrict: true}, nil
		}
		return callback.Fill{}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.GameID, row.Currency, row.Balance = "rollback", req.Game, res.After.Currency, 0
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		_ = sc.SpribeQueue.Dequeue(ctx, req.UserId, req.RollbackProviderTxId)
	}
	res, err := sc.Callback.Cancel(ctx, e)
	switch {
	case err != nil:
		return answer(err, "rollback failed")
	case res.Duplicate:
		return replay(res.Row)
	}
	newBal := vsp.ToUnits(res.After.Yuan, res.After.Currency)
	return reply(codeOK, "ok", txData{
		UserId: req.UserId, OperatorTxId: res.Row.IntTransId, Provider: req.Provider, ProviderTxId: req.ProviderTxId,
		OldBalance: newBal - vsp.ToUnits(money.ToYuan(orig.Amount), res.After.Currency), NewBalance: newBal, Currency: res.After.Currency,
	})
}

// PlayerNotification is Aviator's reality-check callback. The reality check (withdraw code 412) is not implemented, so this
// only acknowledges.
func PlayerNotification(ctx context.Context, sc *svc.ServiceContext, _ *types.SpribeNotificationReq) any {
	if deny := prelude(ctx, sc); deny != nil {
		return deny
	}
	return reply(codeOK, "ok", nil)
}
