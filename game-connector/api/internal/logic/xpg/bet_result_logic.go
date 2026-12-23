package xpg

import (
	"context"
	"errors"
	"strconv"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vxpg "oa.98ent.com/p9/game-connector/pkg/vendors/xpg"
)

// BadBody is what XPG gets for a body that cannot be read.
var BadBody = failure(codeError, "INVALID_REQUEST")

// Wallet is XPG's side of a money callback (handler/callback.Vendor): nothing to verify, and the replies.
type Wallet struct{}

func (Wallet) Open(_ context.Context, _ *svc.ServiceContext, req *types.XpgBetResultReq) (*types.XpgBetResultReq, error) {
	return req, nil
}

func (Wallet) Reply(_ context.Context, _ *types.XpgBetResultReq, res callback.Result, err error) any {
	switch {
	case errors.Is(err, callback.ErrNoPlayer):
		return failure(codeError, "USER_NOT_EXISTS")
	case errors.Is(err, callback.ErrInsufficient):
		return failure(codeInsufficient, "Insufficient balance")
	case err != nil:
		return failure(codeError, "Unknown error")
	case res.Duplicate:
		return failure(codeError, "DULICATE_REQUEST")
	}
	return res.Body
}

// BetResult records one finished round: the bet and the payout in a single call, under the player's wallet lock.
// tag_id is the transaction id (XPG retries), and the bet must be covered by the balance.
func BetResult(ctx context.Context, sc *svc.ServiceContext, req *types.XpgBetResultReq) (callback.Result, error) {
	game := strconv.FormatInt(req.GameId, 10)
	stake := money.ToMinor(cents(req.BetScore))
	bet := callback.Event{
		Vendor: vxpg.Code, Account: req.Account, Key: req.TagId, OrderKey: req.TradeNo, RoundID: req.TradeNo, RoundNo: req.TradeNo,
		GameKey: game, Currency: "USD", Amount: stake, Request: req, BalanceFirst: true, CheckFunds: true,
	}
	settle := bet
	settle.Amount, settle.Valid = money.ToMinor(cents(req.BetScore+req.ChangeScore)), &stake
	settle.CheckFunds, settle.BalanceFirst = false, false
	settle.Response = func(res callback.Result) any { return balanceBody(req.Account, res.After.Yuan) }
	settle.Audit = func(row *orders.Info, res callback.Result) { // the row keeps XPG's own units: cents, and the balance after
		row.Currency, row.Amount, row.Balance, row.BalanceNew = res.After.Currency, req.BetScore, res.After.Minor, res.After.Minor
	}
	return sc.Callback.Then(ctx, bet, settle, callback.Keep)
}
