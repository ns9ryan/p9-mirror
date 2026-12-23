// Package dg holds the logic behind DG's wallet callbacks. DG dictates the response body: always
// HTTP 200 {"code", "msg", "data": {balance, currency, updated_ms}}.
package dg

import (
	"context"
	"errors"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vdg "oa.98ent.com/p9/game-connector/pkg/vendors/dg"

	"github.com/zeromicro/go-zero/core/logx"
)

// DG's reply codes.
const (
	codeOK           = 0
	codeBadRequest   = 1001 // wrong secret key or unreadable body
	codeNoPlayer     = 1002
	codeInsufficient = 1003
	codeDuplicate    = 1004
	codeUnknown      = 1005
)

func ok(yuan float64, currency string, updatedMs int64) types.DgResp {
	return types.DgResp{Code: codeOK, Msg: "success", Data: types.DgRespData{Balance: yuan, Currency: currency, UpdatedMs: updatedMs}}
}

func fail(code int, msg string) types.DgResp { return types.DgResp{Code: code, Msg: msg} }

// BadBody is what DG gets for an unreadable body.
var BadBody = fail(codeBadRequest, "Parameter error")

// authorized checks the secret-key header. A vendor with no usable config is refused (the legacy
// gateway let every call through when the config was missing and the header empty).
func authorized(ctx context.Context, sc *svc.ServiceContext) bool {
	cfg, err := vendorcfg.Load[vdg.Config](ctx, sc.VendorCfg, vdg.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|dg] config unavailable, request refused: %v", err)
		return false
	}
	return cfg.KeyMatches(vendorhttp.Header(ctx, "secret-key"))
}

var denied = fail(codeBadRequest, "Access denied")

func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.DgBalanceReq) any {
	if !authorized(ctx, sc) {
		return denied
	}
	bal, err := sc.Flow.BalanceOf(ctx, vdg.Code, req.UserId, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|dg|u=%s] balance failed: %v", req.UserId, err)
		return fail(codeNoPlayer, "Player does not exist")
	}
	return ok(bal.Yuan, req.Currency, 0)
}

// Wallet is DG's side of a money callback (handler/callback.Vendor): the secret-key check and the replies.
type Wallet[Req any] struct{}

var errDenied, errUnknown = errors.New("dg: access denied"), errors.New("dg: unknown error")

func (Wallet[Req]) Open(ctx context.Context, sc *svc.ServiceContext, req *Req) (*Req, error) {
	if !authorized(ctx, sc) {
		return nil, errDenied
	}
	return req, nil
}

func (Wallet[Req]) Reply(_ context.Context, _ *Req, res callback.Result, err error) any {
	switch {
	case errors.Is(err, errDenied):
		return denied
	case errors.Is(err, callback.ErrNoPlayer):
		return fail(codeNoPlayer, "Player does not exist")
	case errors.Is(err, callback.ErrInsufficient):
		return fail(codeInsufficient, "Player balance is insufficient")
	case err != nil:
		return fail(codeUnknown, "Unknown error")
	case res.Duplicate:
		return fail(codeDuplicate, "Duplicate Order")
	}
	return res.Body
}

// event is what DG's debit and credit have in common.
func event(user, key, betID, round, game string, req any) callback.Event {
	return callback.Event{
		Vendor: vdg.Code, Account: user, Key: key, OrderKey: betID, RoundID: round, RoundNo: round, GameKey: game,
		Request: req, FastDuplicate: true, FailRow: true,
	}
}

func answer(currency string) func(callback.Result) any {
	return func(res callback.Result) any { return ok(res.After.Yuan, currency, res.Row.CreateTime.UnixMilli()) }
}

// Debit places a bet.
func Debit(ctx context.Context, sc *svc.ServiceContext, req *types.DgDebitReq) (callback.Result, error) {
	e := event(req.UserId, req.TransactionId, req.BetId, req.RoundId, req.GameId, req)
	e.Currency, e.Amount, e.Response = req.Currency, money.ToMinor(req.BetAmount), answer(req.Currency)
	var before walletflow.Balance
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error { // DG's funds check is outside the lock
		bal, err := sc.Flow.BalanceOf(ctx, vdg.Code, req.UserId, "")
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|dg|u=%s|k=%s] balance failed: %v", req.UserId, req.TransactionId, err)
			return callback.ErrNoPlayer
		}
		if bal.Yuan < req.BetAmount {
			return callback.ErrInsufficient
		}
		before = *bal
		return nil
	}
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.GameKey, row.GameID, row.Balance = "", req.GameId, before.Minor
	}
	return sc.Callback.Bet(ctx, e)
}

// Credit settles a bet, or cancels it when is_cancel is 1.
func Credit(ctx context.Context, sc *svc.ServiceContext, req *types.DgCreditReq) (callback.Result, error) {
	// "credit_": a credit is told apart from the debit with the same transaction id
	e := event(req.UserId, "credit_"+req.TransactionId, req.BetId, req.RoundId, req.GameId, req)
	e.Response = answer(req.Currency)
	// no currency to the wallet, and no balance-before in the row
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.GameKey, row.GameID, row.Currency, row.Balance = "", req.GameId, req.Currency, 0
	}
	move := sc.Callback.Settle
	if e.Amount = money.ToMinor(req.WinAmount); req.IsCancel == 1 {
		move, e.Amount = sc.Callback.Cancel, money.ToMinor(req.BetAmount)
	}
	res, err := move(ctx, e)
	if errors.Is(err, callback.ErrInsufficient) {
		err = errUnknown // DG's "insufficient" is for debits only
	}
	return res, err
}
