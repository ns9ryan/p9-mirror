package spribe

import (
	"context"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"

	"github.com/zeromicro/go-zero/core/logx"
)

// Spribe has no settled-rounds feed and its spec does not say whether a losing bet gets a deposit of 0, so a bet that has had no
// deposit (and no rollback) for StaleAfter is settled at payout 0, a loss.
//
// ponytail: StaleAfter is a guess (30 minutes in the legacy sweeper too): tune it once Spribe confirms. A deposit that comes late
// still resettles correctly (see the Deposit callback), because the sweeper leaves a settled record of the bet behind.
const (
	SweepInterval = 5 * time.Minute
	StaleAfter    = 30 * time.Minute
	scanBatch     = 500
)

// SweepOrders finds the bet a callback recorded and records the sweeper's own settle.
type SweepOrders interface {
	ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
	Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
}

// Source reads no report: the queue of bets taken and not yet paid is all there is. It is a sweep.Source whose every answer is
// the stale bets of the queue, as a lost round with the stake as valid turnover.
type Source struct {
	q      *sweep.Queue
	orders SweepOrders
	newID  func() string
	now    func() time.Time
}

func NewSource(q *sweep.Queue, o SweepOrders, newID func() string) *Source {
	return &Source{q: q, orders: o, newID: newID, now: time.Now}
}

func (s *Source) Name() string    { return QueueName }
func (s *Source) VenCode() string { return Code }

// Fetch lists the bets queued at least StaleAfter ago. The cursor means nothing here and is returned as it came.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	stale, err := s.q.Stale(ctx, s.now().Add(-StaleAfter).UnixMilli(), scanBatch)
	if err != nil {
		return nil, cursor, err
	}
	var rounds []sweep.Round
	for _, p := range stale {
		bet, _ := s.orders.ByTransID(ctx, p.PlayerID, p.BetNo)
		if bet == nil {
			logx.WithContext(ctx).Infof("[sweep|spribe|u=%s|k=%s] no cached bet, cannot settle it, taken out of the queue", p.PlayerID, p.BetNo)
			_ = s.q.Dequeue(ctx, p.PlayerID, p.BetNo)
			continue
		}
		stake := money.ToYuan(bet.Amount)
		rounds = append(rounds, sweep.Round{
			PlayerID: p.PlayerID, RoundNo: bet.RoundID, GameKey: bet.GameKey,
			Items: []sweep.Item{{
				BetNo: p.BetNo, Outcome: sweep.Lost, Bet: stake, Credit: 0, Valid: &stake,
				After: s.after(bet),
			}},
		})
	}
	return rounds, cursor, nil
}

// after records the settle as a status-3 deposit, so a late deposit takes the resettle path instead of failing.
func (s *Source) after(bet *orders.Info) func(context.Context, sweep.Item, *walletflow.Balance) {
	return func(ctx context.Context, it sweep.Item, bal *walletflow.Balance) {
		s.orders.Save(ctx, &orders.Info{
			TransId: "sweep:" + it.BetNo, OrderID: it.BetNo, UserID: bet.UserID, RoundID: bet.RoundID, GameID: bet.GameID, GameKey: bet.GameKey,
			Amount: 0, Currency: bal.Currency, TransType: "deposit", BalanceNew: bal.Minor, IntTransId: s.newID(),
			WalletLogId: strconv.FormatInt(bal.OrderID, 10), Status: orders.StatusSettled, CreateTime: s.now(),
		}, nil, nil, "")
	}
}
