// Package sg holds the logic behind SG's wallet callbacks. SG dictates the response bodies, so
// each method returns the body to send: failures are HTTP 200 with {"code": n, "message": "..."}.
package sg

import (
	"context"
	"errors"
	"strconv"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vsg "oa.98ent.com/p9/game-connector/pkg/vendors/sg"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	codeOK           = 200
	codeError        = 210 // bad request, unknown user, or any other failure
	codeInsufficient = 206
)

func failure(code int, msg string) map[string]any {
	return map[string]any{"code": code, "message": msg}
}

func cents(v int64) float64 { return float64(v) / vsg.Scale }

func balanceBody(account string, yuan float64) types.SgBalanceRes {
	return types.SgBalanceRes{Code: codeOK, Account: account, Balance: money.FloorMinor(yuan, 2)}
}

// BadBalanceBody and BadBetBody are what SG gets for an unreadable body. The legacy /balance really
// used the key "account" here (a typo), while /bet_result uses "code".
var (
	BadBalanceBody = map[string]any{"account": codeError, "message": "INVALID_REQUEST"}
	BadBetBody     = failure(codeError, "INVALID_REQUEST")
)

func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.SgBalanceReq) any {
	bal, err := sc.Flow.BalanceOf(ctx, vsg.Code, req.Account, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|sg|u=%s] balance failed: %v", req.Account, err)
		return failure(codeError, "USER_NOT_EXISTS")
	}
	return balanceBody(req.Account, bal.Yuan)
}

// Wallet is SG's side of a money callback (handler/callback.Vendor): nothing to verify, and the replies.
type Wallet struct{}

func (Wallet) Open(_ context.Context, _ *svc.ServiceContext, req *types.SgBetResultReq) (*types.SgBetResultReq, error) {
	return req, nil
}

func (Wallet) Reply(_ context.Context, _ *types.SgBetResultReq, res callback.Result, err error) any {
	switch {
	case errors.Is(err, callback.ErrNoPlayer):
		return failure(codeError, "USER_NOT_EXISTS")
	case errors.Is(err, callback.ErrInsufficient):
		return failure(codeInsufficient, "Insufficient balance")
	case err != nil:
		return failure(codeError, "Unknown error")
	}
	return res.Body
}

// BetResult records one finished round: the bet and the payout in a single call, under the player's wallet lock.
// There is no duplicate check on purpose: tag_id is NOT unique per bet (18 of 466 real requests share one with
// another trade_no), so the key is trade_no, and the audit row is stored under tag_id like the legacy one.
func BetResult(ctx context.Context, sc *svc.ServiceContext, req *types.SgBetResultReq) (callback.Result, error) {
	stake := money.ToMinor(cents(req.Bet))
	bet := callback.Event{
		Vendor: vsg.Code, Account: req.Account, Key: req.TradeNo, OrderKey: req.TradeNo, RoundID: req.TradeNo, RoundNo: req.TagId,
		GameKey: strconv.FormatInt(req.GameId, 10), Currency: "USD", Amount: stake, Request: req, BalanceFirst: true, CheckFunds: true,
	}
	settle := bet
	settle.Amount, settle.Valid = money.ToMinor(cents(req.Bet+req.Amount)), &stake
	settle.CheckFunds, settle.BalanceFirst = false, false
	settle.Response = func(res callback.Result) any { return balanceBody(req.Account, res.After.Yuan) }
	settle.Audit = func(row *orders.Info, res callback.Result) {
		row.TransId, row.Currency, row.Amount, row.Balance, row.BalanceNew = req.TagId, res.After.Currency, req.Bet, res.After.Minor, res.After.Minor
	}
	return sc.Callback.Then(ctx, bet, settle, callback.Keep)
}

// End acknowledges the round-end notice. SG expects an empty JSON body (the legacy gateway wrote null).
func End(_ context.Context, _ *svc.ServiceContext, _ *types.SgEndReq) any { return nil }
