package softswiss

import (
	"context"
	"math"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"

	"github.com/zeromicro/go-zero/core/logx"
)

// SoftSwiss has no settlement query, so the legacy sweeper settles what is left of an unfinished round on its own: a round queued by
// its first bet (wallet:softswiss:settle:pending, the legacy key; the bet's data is kept beside it) that has seen no win and no
// Round/Finish for StaleAfter is settled at a payout of 0, a loss, with the stake as its valid bet.
//
// This is not the generic sweep.Runner: there is no report to read, only the rounds the callbacks left open.
const (
	SweepInterval = time.Minute
	// StaleAfter is how long a round may stay open before it is written off.
	StaleAfter = time.Hour
	// MaxAge is how long a queued round may stay if it cannot be settled at all, before it is dropped.
	MaxAge     = 24 * time.Hour
	scanBatch  = 500
	tickExpiry = 3 * time.Minute

	// the cents the amounts are rounded to, as the legacy sweeper did
	scale = 100

	fallbackCurrency = "USD"
)

// The sockets of the sweeper. *walletflow.Flow, *orders.Store and *lock.Locker implement them.
type (
	Settler interface {
		WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
		Settle(ctx context.Context, in walletflow.SettleIn) (*walletflow.Balance, error)
		ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
	}
	BetOrders interface {
		LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
		UpdateStatus(ctx context.Context, userID, transID string, status int, balanceNew int64) error
	}
	TickLock interface {
		TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
	}
)

var _ Settler = (*walletflow.Flow)(nil)

type Sweeper struct {
	st  *State
	w   Settler
	o   BetOrders
	tl  TickLock
	now func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewSweeper(st *State, w Settler, o BetOrders, tl TickLock) *Sweeper {
	return &Sweeper{st: st, w: w, o: o, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *Sweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|softswiss] started, every %v", SweepInterval)
	t := time.NewTicker(SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|softswiss] stopped")
			return
		case <-t.C:
			s.Tick(ctx)
		}
	}
}

// Stop ends the loop and waits for a running tick to finish.
func (s *Sweeper) Stop() {
	if s.cancel != nil {
		s.cancel()
		<-s.done
	}
}

// Tick runs one sweep (exported for tests). Only one instance of the cluster gets the tick lock (the legacy lock name).
func (s *Sweeper) Tick(ctx context.Context) {
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:softswiss:settle", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	n, err := s.st.q.Count(ctx)
	if err != nil {
		logx.Errorf("[sweep|softswiss] reading the queue failed: %v", err)
		return
	}
	if n == 0 {
		return
	}
	s.settleStale(ctx)
	s.dropOld(ctx)
}

func (s *Sweeper) settleStale(ctx context.Context) {
	stale, err := s.st.q.Stale(ctx, s.now().Add(-StaleAfter).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|softswiss] scanning the queue failed: %v", err)
		return
	}
	settled := 0
	for _, p := range stale {
		if s.writeOff(ctx, p.PlayerID, p.BetNo) { // BetNo is the round id
			settled++
		}
	}
	if len(stale) > 0 {
		logx.Infof("[sweep|softswiss] open rounds=%d settled at 0=%d", len(stale), settled)
	}
}

// writeOff settles the stored bet of a round at payout 0. playerID is the vendor's player id the round was queued under.
func (s *Sweeper) writeOff(ctx context.Context, playerID, roundID string) bool {
	bet, err := s.st.PendingBet(ctx, playerID, roundID)
	if err != nil {
		logx.Errorf("[sweep|softswiss|u=%s|k=%s] reading the pending bet failed: %v", playerID, roundID, err)
		return false
	}
	did := false
	lockErr := s.w.WithUser(ctx, walletflow.ParseUsername(bet.LoginName), func(ctx context.Context) error {
		betAmt := math.Round(bet.BetAmount*scale) / scale
		ccy := bet.Currency
		if ccy == "" {
			ccy = fallbackCurrency
		}
		settled, err := s.w.Settle(ctx, walletflow.SettleIn{VenCode: Code, Username: bet.LoginName, GameKey: bet.GameTypeID, OrderKey: bet.TransferNo, Currency: ccy, Payout: 0})
		if err != nil {
			logx.Errorf("[sweep|softswiss|u=%s|k=%s] settle failed, the round stays queued for the next tick: player=%s round=%s bet_no=%s: %v",
				bet.LoginName, bet.TransferNo, bet.LoginName, roundID, bet.TransferNo, err)
			return nil
		}
		if err := s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: bet.LoginName, GameKey: bet.GameTypeID, OrderKey: bet.TransferNo, Valid: betAmt}); err != nil {
			logx.Infof("[sweep|softswiss|u=%s|k=%s] confirm valid failed round=%s: %v", bet.LoginName, bet.TransferNo, roundID, err)
		}
		// the cached order of the bet gets the status the legacy sweeper gave (2: it never told a win from a loss)
		if o, _ := s.o.LastByOrderID(ctx, bet.LoginName, bet.TransferNo); o != nil {
			if err := s.o.UpdateStatus(ctx, bet.LoginName, o.TransId, 2, settled.Minor); err != nil {
				logx.Infof("[sweep|softswiss|u=%s|k=%s] updating the cached order failed (ignored): %v", bet.LoginName, bet.TransferNo, err)
			}
		}
		if err := s.st.DequeueBet(ctx, playerID, roundID); err != nil {
			logx.Errorf("[sweep|softswiss|u=%s|k=%s] dequeue failed: %v", bet.LoginName, bet.TransferNo, err)
			return nil
		}
		did = true
		logx.Infof("[sweep|softswiss|u=%s|k=%s] settled at 0: round=%s bet_no=%s bet=%.2f balance=%.2f", bet.LoginName, bet.TransferNo, roundID, bet.TransferNo, betAmt, settled.Yuan)
		return nil
	})
	if lockErr != nil {
		logx.Infof("[sweep|softswiss|u=%s|k=%s] could not get the player lock, skipped: %v", bet.LoginName, roundID, lockErr)
		return false
	}
	return did
}

// dropOld gives up on rounds that stayed queued past MaxAge: they could not be settled.
func (s *Sweeper) dropOld(ctx context.Context) {
	old, err := s.st.q.Stale(ctx, s.now().Add(-MaxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|softswiss] scanning for old rounds failed: %v", err)
		return
	}
	for _, pb := range old {
		logx.Infof("[sweep|softswiss|u=%s|k=%s] open round waited past the maximum age with no result, dropped: queued %s",
			pb.PlayerID, pb.BetNo, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
		if err := s.st.DequeueBet(ctx, pb.PlayerID, pb.BetNo); err != nil {
			logx.Errorf("[sweep|softswiss|u=%s|k=%s] dropping the round failed: %v", pb.PlayerID, pb.BetNo, err)
		}
	}
}
