package zhifeng

import (
	"context"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vzf "oa.98ent.com/p9/game-connector/pkg/vendors/zhifeng"

	"github.com/zeromicro/go-zero/core/logx"
)

// The sports calls (/sports/*). The legacy handlers did not check the result of their wallet calls and crashed when
// one failed; here a failed wallet call answers SC_UNKNOWN_ERROR. Money that moves with no bet to settle against (a
// lowered stake, a resettle difference, an adjustment) was a bet with a negative stake in the legacy gateway; here it
// is a credit or debit of its own, which is what that was for.

type (
	sportsBetReq struct {
		TraceID               string        `json:"traceId"`
		Username              string        `json:"username"`
		TransactionID         string        `json:"transactionId"`
		ExternalTransactionID string        `json:"externalTransactionId"`
		BetID                 string        `json:"betId"`
		RoundID               string        `json:"roundId"`
		BetAmount             float64       `json:"betAmount"`
		GameCode              string        `json:"gameCode"`
		Currency              string        `json:"currency"`
		BetType               int           `json:"betType"` // 1 single, 2 parlay
		OddsType              int           `json:"oddsType,omitempty"`
		Odds                  float64       `json:"odds,omitempty"`
		Timestamp             int64         `json:"timestamp"`
		MultipleBetIds        []multipleBet `json:"multipleBetIds,omitempty"` // the legs of a parlay
	}
	multipleBet struct {
		BetID     string  `json:"betId"`
		BetAmount float64 `json:"betAmount"`
	}
	sportsUpdateBetReq struct {
		TraceID               string  `json:"traceId"`
		Username              string  `json:"username"`
		TransactionID         string  `json:"transactionId"`
		ExternalTransactionID string  `json:"externalTransactionId"`
		BetID                 string  `json:"betId"`
		RoundID               string  `json:"roundId"`
		BetAmount             float64 `json:"betAmount"`
		NewBetAmount          float64 `json:"newBetAmount"`
		CreditAmount          float64 `json:"creditAmount"` // betAmount - newBetAmount: what goes back to the player
		GameCode              string  `json:"gameCode"`
		Currency              string  `json:"currency"`
		OddsType              int     `json:"oddsType,omitempty"`
		Odds                  float64 `json:"odds,omitempty"`
		Timestamp             int64   `json:"timestamp"`
	}
	sportsRefundReq struct {
		TraceID               string `json:"traceId"`
		Username              string `json:"username"`
		TransactionID         string `json:"transactionId"`
		ExternalTransactionID string `json:"externalTransactionId"`
		BetID                 string `json:"betId"`
		RoundID               string `json:"roundId"`
		GameCode              string `json:"gameCode"`
		Currency              string `json:"currency"`
		Timestamp             int64  `json:"timestamp"`
	}
	sportsSettledReq struct {
		TraceID               string  `json:"traceId"`
		Username              string  `json:"username"`
		TransactionID         string  `json:"transactionId"`
		ExternalTransactionID string  `json:"externalTransactionId"`
		BetID                 string  `json:"betId"`
		RoundID               string  `json:"roundId"`
		BetAmount             float64 `json:"betAmount"`
		WinAmount             float64 `json:"winAmount"`
		EffectiveTurnover     float64 `json:"effectiveTurnover"`
		WinLoss               float64 `json:"winLoss"`
		GameCode              string  `json:"gameCode"`
		Currency              string  `json:"currency"`
		Timestamp             int64   `json:"timestamp"`
	}
	sportsResettleReq struct {
		TraceID               string  `json:"traceId"`
		Username              string  `json:"username"`
		TransactionID         string  `json:"transactionId"`
		ExternalTransactionID string  `json:"externalTransactionId"`
		BetID                 string  `json:"betId"`
		RoundID               string  `json:"roundId"`
		BetAmount             float64 `json:"betAmount"`
		WinAmount             float64 `json:"winAmount"`
		NewWinAmount          float64 `json:"newWinAmount"`
		WinLoss               float64 `json:"winLoss"`
		DebitAmount           float64 `json:"debitAmount"`
		CreditAmount          float64 `json:"creditAmount"`
		GameCode              string  `json:"gameCode"`
		Currency              string  `json:"currency"`
		Timestamp             int64   `json:"timestamp"`
	}
	sportsAdjustmentReq struct {
		TraceID               string  `json:"traceId"`
		Username              string  `json:"username"`
		TransactionID         string  `json:"transactionId"`
		ExternalTransactionID string  `json:"externalTransactionId"`
		RoundID               string  `json:"roundId"`
		Amount                float64 `json:"amount"`
		Currency              string  `json:"currency"`
		Timestamp             int64   `json:"timestamp"`
	}
)

// SportsBet takes a sports bet: one order for a single, one order per leg for a parlay that lists its legs.
func SportsBet(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[sportsBetReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.BetID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		if before.Yuan < p.BetAmount {
			return c.fail(scNoFunds)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		legs := p.MultipleBetIds
		if p.BetType != 2 || len(legs) == 0 {
			legs = []multipleBet{{BetID: p.BetID, BetAmount: p.BetAmount}}
		}
		prev := before.Yuan
		var after *walletflow.Balance
		for _, leg := range legs {
			after, err = c.f.Bet(ctx, walletflow.BetIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: leg.BetID,
				RoundNo: p.RoundID, Currency: p.Currency, Amount: leg.BetAmount, At: atMs(p.Timestamp)})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s sports bet %s failed: %v", c.tag(), leg.BetID, err)
				c.failed(ctx, p.RoundID, p.TransactionID, "CreateOrder failed: "+err.Error())
				return c.fail(scUnknown)
			}
			c.save(ctx, &orders.Info{TransId: p.TransactionID, OrderID: leg.BetID, RoundID: p.RoundID, Amount: money.ToMinor(leg.BetAmount), TransType: "bet",
				GameKey: p.GameCode, Status: orders.StatusOpen}, prev, after)
			prev = after.Yuan
		}
		return c.ok(after.Yuan)
	})
}

// updateBetWait is how long SportsUpdateBet waits for the bet it changes: the two calls can arrive together.
var updateBetWait = time.Second

// SportsUpdateBet lowers a bet's stake: creditAmount goes back to the player.
func SportsUpdateBet(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[sportsUpdateBetReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.BetID, p)
	// Wait for the bet outside the lock, so the bet call can get in.
	var bet *orders.Info
	for i := 0; i < 5 && bet == nil; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return c.fail(scUnknown)
			case <-time.After(updateBetWait):
			}
		}
		if c.seen(ctx, p.TransactionID) {
			break
		}
		bet = c.byOrder(ctx, p.BetID)
	}
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		if bet == nil {
			return c.fail(scNoTransaction)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		after, err := c.f.Direct(ctx, walletflow.DirectIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.TransactionID,
			RoundNo: p.RoundID, Currency: p.Currency, Amount: p.CreditAmount})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s sports update-bet failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "CreateOrder failed: "+err.Error())
			return c.fail(scUnknown)
		}
		c.save(ctx, &orders.Info{TransId: p.TransactionID, OrderID: p.BetID, RoundID: p.RoundID, Amount: money.ToMinor(p.BetAmount), TransType: "bet",
			GameKey: p.GameCode, Status: orders.StatusOpen}, before.Yuan, after)
		return c.ok(after.Yuan)
	})
}

// SportsRefund cancels a bet and gives its stake back. The legacy gateway kept no record of a refund; one is kept
// here, so a resend is answered instead of being sent to the wallet a second time.
func SportsRefund(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[sportsRefundReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.BetID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		bet := c.byOrder(ctx, p.BetID)
		if bet == nil {
			return c.fail(scNoTransaction)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		stake := money.ToYuan(bet.Amount)
		after, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.BetID,
			Currency: p.Currency, Refund: stake})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s sports refund failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "CancelOrder failed: "+err.Error())
			return c.fail(scUnknown)
		}
		c.save(ctx, &orders.Info{TransId: p.TransactionID, RoundID: p.RoundID, Amount: bet.Amount, TransType: "cancel",
			GameKey: p.GameCode, Status: orders.StatusCancelled}, before.Yuan, after)
		return c.ok(after.Yuan)
	})
}

// SportsSettled pays a bet out (winAmount is the payout) and closes it.
func SportsSettled(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[sportsSettledReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.BetID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.byOrder(ctx, p.BetID) == nil {
			return c.fail(scNoTransaction)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		after, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.BetID,
			Currency: p.Currency, Payout: p.WinAmount})
		if alreadySettled(err) {
			return c.ok(before.Yuan) // settled before: the balance as it is, nothing paid twice
		}
		if err != nil {
			logx.WithContext(ctx).Errorf("%s sports settled failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "SettleOrder failed: "+err.Error())
			return c.fail(scUnknown)
		}
		c.confirmValid(ctx, p.GameCode, p.BetID, p.EffectiveTurnover, p.BetAmount)
		return c.ok(after.Yuan)
	})
}

// SportsResettle changes a settled bet's result: creditAmount is paid to the player, or debitAmount taken (a debit
// wins when both are sent, as before).
func SportsResettle(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[sportsResettleReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.BetID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		if c.byOrder(ctx, p.BetID) == nil {
			return c.fail(scNoTransaction)
		}
		amount := 0.0
		if p.CreditAmount > 0 {
			amount = p.CreditAmount
		}
		if p.DebitAmount > 0 {
			if before.Yuan-p.DebitAmount < 0 {
				return c.fail(scNoFunds)
			}
			amount = -p.DebitAmount
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		after, err := c.f.Direct(ctx, walletflow.DirectIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.TransactionID,
			RoundNo: p.RoundID, Currency: p.Currency, Amount: amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s sports resettle failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "CreateOrder failed: "+err.Error())
			return c.fail(scInvalid)
		}
		c.save(ctx, &orders.Info{TransId: p.TransactionID, RoundID: p.RoundID, Amount: money.ToMinor(p.BetAmount), TransType: "settle",
			GameKey: p.GameCode, Status: orders.StatusSettled}, before.Yuan, after)
		return c.ok(after.Yuan)
	})
}

// SportsAdjustment moves money with no bet: a positive amount is paid to the player, a negative one taken.
func SportsAdjustment(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[sportsAdjustmentReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.TransactionID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		if before.Yuan+p.Amount < 0 {
			return c.fail(scNoFunds)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		after, err := c.f.Direct(ctx, walletflow.DirectIn{VenCode: vzf.Code, Username: p.Username, GameKey: vzf.AdjustmentGame, OrderKey: p.TransactionID,
			RoundNo: p.RoundID, Currency: p.Currency, Amount: p.Amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s sports adjustment failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "CreateOrder failed: "+err.Error())
			return c.fail(scUnknown)
		}
		c.save(ctx, &orders.Info{TransId: p.TransactionID, RoundID: p.RoundID, Amount: money.ToMinor(p.Amount), TransType: "payout",
			Status: orders.StatusSettled}, before.Yuan, after)
		return c.ok(after.Yuan)
	})
}
