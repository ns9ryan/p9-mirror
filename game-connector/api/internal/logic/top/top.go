// Package top holds the logic behind TOP's (Betby sportsbook) wallet callbacks.
//
// Every call is {"payload": "<RS256 JWT>"}; the JWT's "payload" claim is the real request. Answers use
// Betby's shapes: HTTP 200 with the transaction, HTTP 400 {"code", "message"} for refusals, and for some
// failures HTTP 500 with an empty object. Amounts are cents; one bet slip is one wallet order.
package top

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vtop "oa.98ent.com/p9/game-connector/pkg/vendors/top"

	"github.com/zeromicro/go-zero/core/logx"
)

// Betby error codes.
const (
	codeNoPlayer       = 1006
	codeNotEnough      = 2001
	codeBadCurrency    = 2002
	codeNoParent       = 2003
	codeBadRequest     = 2004
	codeInvalidJWT     = 2005
	rollbackCategory   = 8
	invalidCurrencyMsg = "invalid currency" // what game-vendor-service says when the currency pair is refused
)

// Scale is the amount unit of Betby-family vendors: integer cents.
const Scale = 100

// Vendor is what differs between vendors that speak Betby's protocol (TOP, Betby): the code and game key
// the wallet knows them by, the currency they are answered in, and the keys that verify their callbacks.
type Vendor struct {
	Code, GameKey, Currency string
	Log                     string // tag in log lines
	Keys                    *vtop.Keys
	// Strict is Betby's behavior: a callback whose payload fails is refused with the code and message
	// (TOP answers HTTP 500), and a negative amount on make and lost is refused.
	Strict bool
}

func refuse(code int, msg string) vendorhttp.Status {
	return vendorhttp.Status{Code: 400, Body: map[string]any{"code": code, "message": msg}}
}

// serverError is HTTP 500 with an empty JSON object.
var serverError = vendorhttp.Status{Code: 500, Body: map[string]any{}}

func (v Vendor) payloadFail(code int, msg string) any {
	if v.Strict {
		return refuse(code, msg)
	}
	return serverError
}

// BadBody is what a body that is not JSON gets (the same as a payload we cannot read).
var BadBody = refuse(codeBadRequest, "Bad request")

type transaction struct {
	ID          string  `json:"id"`
	BetSlipID   string  `json:"betslip_id"`
	PlayerID    string  `json:"player_id"`
	ExtPlayerID string  `json:"ext_player_id"`
	Timestamp   float64 `json:"timestamp"`
	Amount      int64   `json:"amount"`
	Currency    string  `json:"currency"`
	Operation   string  `json:"operation"`
}

// txResponse is the transaction answer of make / refund / rollback (win has its own field names but the same JSON).
type txResponse struct {
	Id                  string `json:"id"`
	ExtTransactionID    string `json:"ext_transaction_id"`
	ParentTransactionID string `json:"parent_transaction_id"`
	UserId              string `json:"user_id"`
	Operation           string `json:"operation"`
	Amount              int64  `json:"amount"`
	Currency            string `json:"currency"`
	Balance             int64  `json:"balance"`
}

type lostResponse struct {
	ID                  string `json:"id"`
	ExtTransactionID    string `json:"ext_transaction_id"`
	ParentTransactionID string `json:"parent_transaction_id"`
	UserID              string `json:"user_id"`
	Operation           string `json:"operation"`
	Balance             int64  `json:"balance"`
}

// open verifies the JWT of a callback and decodes its payload into T. On failure it returns Betby's
// error code and message.
func open[T any](ctx context.Context, v Vendor, _ *types.TopPayloadReq) (*T, int, string) {
	var env struct {
		Payload string `json:"payload"`
	}
	if err := json.Unmarshal(vendorhttp.Body(ctx), &env); err != nil || env.Payload == "" {
		return nil, codeBadRequest, "Bad request"
	}
	raw, err := v.Keys.Payload(ctx, env.Payload)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|"+v.Log+"] payload rejected: %v", err)
		return nil, codeInvalidJWT, "Invalid JWT token"
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, codeBadRequest, "Bad request"
	}
	return &out, 0, ""
}

func cents(yuan float64) int64 { return money.FloorMinor(yuan, 2) }

// locked runs fn under the player's wallet lock; a lock failure is HTTP 500.
func (v Vendor) locked(ctx context.Context, sc *svc.ServiceContext, extPlayer string, fn func(ctx context.Context) any) any {
	userID := walletflow.ParseUsername(extPlayer)
	if userID == 0 {
		return refuse(codeNoPlayer, "Player not found")
	}
	var out any
	if err := sc.Flow.WithUser(ctx, userID, func(ctx context.Context) error { out = fn(ctx); return nil }); err != nil {
		logx.WithContext(ctx).Errorf("[cb|"+v.Log+"|u=%s] lock failed: %v", extPlayer, err)
		return serverError
	}
	return out
}

// ---- balance --------------------------------------------------------------------------------------

type balanceReq struct {
	ExtPlayerID string `json:"ext_player_id"`
	SessionID   string `json:"session_id"`
}

func (v Vendor) Balance(ctx context.Context, sc *svc.ServiceContext, req *types.TopPayloadReq) any {
	p, _, _ := open[balanceReq](ctx, v, req)
	if p == nil {
		return refuse(codeBadRequest, "Bad request")
	}
	bal, err := sc.Flow.BalanceOf(ctx, v.Code, p.ExtPlayerID, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|"+v.Log+"|u=%s] balance failed: %v", p.ExtPlayerID, err)
		return map[string]any{"code": codeNoPlayer, "message": "Player not found"} // HTTP 200, as before
	}
	return map[string]any{"user_id": p.ExtPlayerID, "currency": v.Currency, "balance": cents(bal.Yuan)}
}

// ---- bet make -------------------------------------------------------------------------------------

type betMakeReq struct {
	Amount      int64        `json:"amount"`
	Currency    string       `json:"currency"`
	PlayerID    string       `json:"player_id"`
	Transaction *transaction `json:"transaction"`
}

func (v Vendor) BetMake(ctx context.Context, sc *svc.ServiceContext, req *types.TopPayloadReq) any {
	p, code, msg := open[betMakeReq](ctx, v, req)
	if p == nil {
		return v.payloadFail(code, msg)
	}
	t := p.Transaction
	if t == nil || (v.Strict && t.Amount < 0) {
		return refuse(codeBadRequest, "Bad request")
	}
	f, tag := sc.Flow, "[cb|"+v.Log+"|u="+t.ExtPlayerID+"|k="+t.ID+"]"
	return v.locked(ctx, sc, t.ExtPlayerID, func(ctx context.Context) any {
		before, err := f.BalanceOf(ctx, v.Code, t.ExtPlayerID, t.Currency)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s balance failed: %v", tag, err)
			return refuse(codeNoPlayer, "Player not found")
		}
		if o, _ := f.Orders().ByTransID(ctx, t.ExtPlayerID, t.ID); o != nil {
			if o.Status == orders.StatusCancelled { // discarded earlier: the bet must not be taken now
				return refuse(codeBadRequest, "Bad request")
			}
			return txResponse{Id: o.IntTransId, ExtTransactionID: t.ID, UserId: p.PlayerID, Operation: t.Operation, Amount: p.Amount, Currency: p.Currency, Balance: o.BalanceNew}
		}
		if cents(before.Yuan) < p.Amount {
			return refuse(codeNotEnough, "Not enough money")
		}
		if before.Msg == invalidCurrencyMsg {
			return refuse(codeBadCurrency, "Invalid Currency")
		}
		b, err := f.Bet(ctx, walletflow.BetIn{
			VenCode: v.Code, Username: t.ExtPlayerID, GameKey: v.GameKey, OrderKey: t.BetSlipID, RoundNo: t.BetSlipID,
			Currency: t.Currency, Amount: float64(p.Amount) / Scale, At: time.UnixMilli(int64(t.Timestamp * 1000)),
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s create order failed: %v", tag, err)
			if walletflow.IsInsufficientBalance(err) {
				return refuse(codeNotEnough, "Not enough money")
			}
			return serverError
		}
		id := sc.ID.String()
		rsp := txResponse{Id: id, ExtTransactionID: t.ID, UserId: p.PlayerID, Operation: t.Operation, Amount: p.Amount, Currency: p.Currency, Balance: cents(b.Yuan)}
		now := time.Now()
		f.Orders().Save(ctx, &orders.Info{
			TransId: t.ID, OrderID: t.BetSlipID, RoundID: t.BetSlipID, UserID: t.ExtPlayerID, Amount: t.Amount, Currency: t.Currency,
			TransType: "bet", GameKey: v.GameKey, Balance: cents(before.Yuan), BalanceNew: cents(b.Yuan),
			Status: orders.StatusOpen, IntTransId: id, WalletLogId: strconv.FormatInt(b.OrderID, 10), CreateTime: now, UpdateTime: now,
		}, p, rsp, "")
		return rsp
	})
}

// ---- commit / settlement (acknowledged, nothing to do) ---------------------------------------------

type statusReq struct {
	Status           string `json:"status"`
	BetTransactionID string `json:"bet_transaction_id"`
}

func (v Vendor) BetCommit(ctx context.Context, sc *svc.ServiceContext, req *types.TopPayloadReq) any {
	if p, code, msg := open[statusReq](ctx, v, req); p == nil {
		if v.Strict { // Betby answers this one with "msg", not "message"
			return vendorhttp.Status{Code: 400, Body: map[string]any{"code": code, "msg": msg}}
		}
		return refuse(codeBadRequest, msg)
	}
	return map[string]any{}
}

func (v Vendor) BetSettlement(ctx context.Context, sc *svc.ServiceContext, req *types.TopPayloadReq) any {
	if p, _, _ := open[statusReq](ctx, v, req); p == nil {
		return refuse(codeBadRequest, "Bad request")
	}
	return "" // Betby gets an empty JSON string here
}

// ---- refund / win / lost / rollback ---------------------------------------------------------------

type txReq struct {
	Amount           int64        `json:"amount"`
	Currency         string       `json:"currency"`
	BetTransactionID string       `json:"bet_transaction_id"`
	Transaction      *transaction `json:"transaction"`
}

// settleCommon is the part refund, win, lost and rollback share: lock the player, find the player, answer a
// repeated transaction from the record, find the bet slip's last order, then run fn.
// checkCurrency says whether the player's currency pair is validated first.
func (v Vendor) settleCommon(ctx context.Context, sc *svc.ServiceContext, t *transaction, tag string, noPlayer any, checkCurrency bool,
	replay func(o *orders.Info) any, fn func(ctx context.Context, before *walletflow.Balance, last *orders.Info) any) any {
	f := sc.Flow
	return v.locked(ctx, sc, t.ExtPlayerID, func(ctx context.Context) any {
		before, err := f.BalanceOf(ctx, v.Code, t.ExtPlayerID, t.Currency)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s balance failed: %v", tag, err)
			return noPlayer
		}
		if checkCurrency && before.Msg == invalidCurrencyMsg {
			return refuse(codeBadCurrency, "Invalid Currency")
		}
		if o, _ := f.Orders().ByTransID(ctx, t.ExtPlayerID, t.ID); o != nil {
			return replay(o)
		}
		last, _ := f.Orders().LastByRoundID(ctx, t.ExtPlayerID, t.BetSlipID)
		if last == nil {
			return refuse(codeNoParent, "Parent transaction not found")
		}
		return fn(ctx, before, last)
	})
}

func replayTx(t *transaction, amountFromOrder bool) func(o *orders.Info) any {
	return func(o *orders.Info) any {
		r := txResponse{Id: o.IntTransId, ExtTransactionID: t.ID, ParentTransactionID: o.LastIntTransId, UserId: t.ExtPlayerID, Operation: t.Operation, Amount: t.Amount, Currency: t.Currency, Balance: o.BalanceNew}
		if amountFromOrder {
			r.Amount, r.Currency = o.Amount, o.Currency
		}
		return r
	}
}

func (v Vendor) saveFollowUp(ctx context.Context, sc *svc.ServiceContext, t *transaction, kind string, status int, before, after int64, id, parent, walletLog string, req, rsp any) {
	now := time.Now()
	sc.Flow.Orders().Save(ctx, &orders.Info{
		TransId: t.ID, OrderID: t.BetSlipID, RoundID: t.BetSlipID, UserID: t.ExtPlayerID, Amount: t.Amount, Currency: t.Currency,
		TransType: kind, GameKey: v.GameKey, Balance: before, BalanceNew: after, Status: status,
		IntTransId: id, LastIntTransId: parent, WalletLogId: walletLog, CreateTime: now, UpdateTime: now,
	}, req, rsp, "")
}

func (v Vendor) BetRefund(ctx context.Context, sc *svc.ServiceContext, req *types.TopPayloadReq) any {
	p, code, msg := open[txReq](ctx, v, req)
	if p == nil {
		return v.payloadFail(code, msg)
	}
	t := p.Transaction
	if t == nil {
		return refuse(codeBadRequest, "Bad request")
	}
	tag := "[cb|" + v.Log + "|u=" + t.ExtPlayerID + "|k=" + t.ID + "]"
	return v.settleCommon(ctx, sc, t, tag, refuse(codeNoPlayer, "Player not found"), true, replayTx(t, true),
		func(ctx context.Context, before *walletflow.Balance, last *orders.Info) any {
			f := sc.Flow
			c, err := f.Cancel(ctx, walletflow.CancelIn{VenCode: v.Code, Username: t.ExtPlayerID, GameKey: v.GameKey, OrderKey: t.BetSlipID, Currency: t.Currency, Refund: float64(t.Amount) / Scale})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s cancel failed: %v", tag, err)
				return serverError
			}
			if err := f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: v.Code, Username: t.ExtPlayerID, GameKey: v.GameKey, OrderKey: t.BetSlipID}); err != nil {
				logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", tag, err)
			}
			id := sc.ID.String()
			rsp := txResponse{Id: id, ExtTransactionID: t.ID, ParentTransactionID: last.IntTransId, UserId: t.ExtPlayerID, Operation: t.Operation, Amount: t.Amount, Currency: t.Currency, Balance: cents(c.Yuan)}
			v.saveFollowUp(ctx, sc, t, "cancel", orders.StatusCancelled, cents(before.Yuan), cents(c.Yuan), id, last.IntTransId, strconv.FormatInt(c.OrderID, 10), p, rsp)
			return rsp
		})
}

func (v Vendor) BetWin(ctx context.Context, sc *svc.ServiceContext, req *types.TopPayloadReq) any {
	p, code, msg := open[txReq](ctx, v, req)
	if p == nil {
		return v.payloadFail(code, msg)
	}
	t := p.Transaction
	if t == nil || t.Amount < 0 {
		return refuse(codeBadRequest, "Bad request")
	}
	tag := "[cb|" + v.Log + "|u=" + t.ExtPlayerID + "|k=" + t.ID + "]"
	return v.settleCommon(ctx, sc, t, tag, refuse(codeNoPlayer, "Player not found"), false, replayTx(t, true),
		func(ctx context.Context, before *walletflow.Balance, last *orders.Info) any {
			f := sc.Flow
			s, err := f.Settle(ctx, walletflow.SettleIn{VenCode: v.Code, Username: t.ExtPlayerID, GameKey: v.GameKey, OrderKey: t.BetSlipID, Currency: t.Currency, Payout: float64(p.Amount) / Scale})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s settle failed: %v", tag, err)
				return serverError
			}
			if err := f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: v.Code, Username: t.ExtPlayerID, GameKey: v.GameKey, OrderKey: t.BetSlipID, Valid: float64(last.Amount) / Scale}); err != nil {
				logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", tag, err)
			}
			id := sc.ID.String()
			rsp := txResponse{Id: id, ExtTransactionID: t.ID, ParentTransactionID: last.IntTransId, UserId: t.ExtPlayerID, Operation: t.Operation, Amount: p.Amount, Currency: p.Currency, Balance: cents(s.Yuan)}
			v.saveFollowUp(ctx, sc, t, "settle", orders.StatusSettled, cents(before.Yuan), cents(s.Yuan), id, last.IntTransId, strconv.FormatInt(s.OrderID, 10), p, rsp)
			return rsp
		})
}

func (v Vendor) BetLost(ctx context.Context, sc *svc.ServiceContext, req *types.TopPayloadReq) any {
	p, code, msg := open[txReq](ctx, v, req)
	if p == nil {
		return v.payloadFail(code, msg)
	}
	t := p.Transaction
	if t == nil {
		return refuse(codeBadRequest, "Bad request")
	}
	tag := "[cb|" + v.Log + "|u=" + t.ExtPlayerID + "|k=" + t.ID + "]"
	replay := func(o *orders.Info) any {
		return lostResponse{ID: o.IntTransId, ExtTransactionID: t.ID, ParentTransactionID: o.LastIntTransId, UserID: t.ExtPlayerID, Operation: t.Operation, Balance: o.BalanceNew}
	}
	return v.settleCommon(ctx, sc, t, tag, refuse(codeNoPlayer, "Player not found"), true, replay,
		func(ctx context.Context, before *walletflow.Balance, last *orders.Info) any {
			f := sc.Flow
			s, err := f.Settle(ctx, walletflow.SettleIn{VenCode: v.Code, Username: t.ExtPlayerID, GameKey: v.GameKey, OrderKey: t.BetSlipID, Currency: t.Currency, Payout: float64(p.Amount) / Scale})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s settle failed: %v", tag, err)
				return serverError
			}
			if err := f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: v.Code, Username: t.ExtPlayerID, GameKey: v.GameKey, OrderKey: t.BetSlipID, Valid: float64(last.Amount) / Scale}); err != nil {
				logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", tag, err)
			}
			id := sc.ID.String()
			rsp := lostResponse{ID: id, ExtTransactionID: t.ID, ParentTransactionID: last.IntTransId, UserID: t.ExtPlayerID, Operation: t.Operation, Balance: cents(s.Yuan)}
			v.saveFollowUp(ctx, sc, t, "settle", 4, cents(before.Yuan), cents(s.Yuan), id, last.IntTransId, strconv.FormatInt(s.OrderID, 10), p, rsp)
			return rsp
		})
}

// BetRollback takes a settled bet back to open. Betby requires this to succeed even when the player's
// balance would go negative.
func (v Vendor) BetRollback(ctx context.Context, sc *svc.ServiceContext, req *types.TopPayloadReq) any {
	p, code, msg := open[txReq](ctx, v, req)
	if p == nil {
		return v.payloadFail(code, msg)
	}
	t := p.Transaction
	if t == nil {
		return refuse(codeBadRequest, "Bad request")
	}
	tag := "[cb|" + v.Log + "|u=" + t.ExtPlayerID + "|k=" + t.ID + "]"
	// An unknown player is "parent not found" here, not "player not found".
	return v.settleCommon(ctx, sc, t, tag, refuse(codeNoParent, "Parent transaction not found"), true, replayTx(t, false),
		func(ctx context.Context, before *walletflow.Balance, last *orders.Info) any {
			amount := float64(t.Amount) / Scale
			if last.Status == 4 { // a lost bet paid nothing, so nothing is taken back
				amount = 0
			}
			r, err := sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: v.Code, Username: t.ExtPlayerID, GameKey: v.GameKey, OrderKey: t.BetSlipID, Currency: t.Currency, Category: rollbackCategory, Amount: amount})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s rollback failed: %v", tag, err)
				return serverError
			}
			id := sc.ID.String()
			// The balance in the answer is the one before minus the amount (legacy "temp fix for rollback accuracy").
			rsp := txResponse{Id: id, ExtTransactionID: t.ID, ParentTransactionID: last.IntTransId, UserId: t.ExtPlayerID, Operation: t.Operation, Amount: t.Amount, Currency: t.Currency, Balance: cents(before.Yuan) - t.Amount}
			v.saveFollowUp(ctx, sc, t, "cancel", orders.StatusCancelled, cents(before.Yuan), cents(r.Yuan), id, last.IntTransId, strconv.FormatInt(r.OrderID, 10), p, rsp)
			return rsp
		})
}

// ---- discard --------------------------------------------------------------------------------------

type discardReq struct {
	ExtPlayerID   string `json:"ext_player_id"`
	TransactionID string `json:"transaction_id"`
	Reason        string `json:"reason"`
}

// BetDiscard voids a bet. If the bet was never seen, a placeholder is stored so a bet_make that arrives
// later for the same transaction is refused.
func (v Vendor) BetDiscard(ctx context.Context, sc *svc.ServiceContext, req *types.TopPayloadReq) any {
	p, _, _ := open[discardReq](ctx, v, req)
	if p == nil {
		return refuse(codeBadRequest, "Bad request")
	}
	tag := "[cb|" + v.Log + "|u=" + p.ExtPlayerID + "|k=" + p.TransactionID + "]"
	return v.locked(ctx, sc, p.ExtPlayerID, func(ctx context.Context) any {
		return v.discard(ctx, sc, p, tag)
	})
}

func (v Vendor) discard(ctx context.Context, sc *svc.ServiceContext, p *discardReq, tag string) any {
	f := sc.Flow
	o, err := f.Orders().ByTransID(ctx, p.ExtPlayerID, p.TransactionID)
	if err != nil {
		return serverError
	}
	if o == nil {
		if err := f.Orders().Add(ctx, &orders.Info{TransId: p.TransactionID, UserID: p.ExtPlayerID, Status: orders.StatusCancelled}); err != nil {
			logx.WithContext(ctx).Errorf("%s caching the placeholder failed: %v", tag, err)
		}
		return map[string]any{}
	}
	if _, err := f.Cancel(ctx, walletflow.CancelIn{VenCode: v.Code, Username: p.ExtPlayerID, GameKey: v.GameKey, OrderKey: o.OrderID, Currency: o.Currency, Refund: float64(o.Amount) / Scale}); err != nil {
		logx.WithContext(ctx).Errorf("%s cancel failed: %v", tag, err)
		return serverError
	}
	if err := f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: v.Code, Username: p.ExtPlayerID, GameKey: v.GameKey, OrderKey: o.OrderID}); err != nil {
		logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", tag, err)
	}
	return map[string]any{}
}
