package lucifergaming

import (
	"context"
	"math"
	"strconv"
	"sync"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"

	"github.com/zeromicro/go-zero/core/logx"
)

// The LuciferGaming sweeper has no "settled since" feed to page through: the pending queue is the exact set of bets to ask about, and the
// vendor's bet-record query is asked once for each (by the vendor's own id, which the bet callback stored). A bet the vendor shows settled,
// cancelled or refunded is settled or cancelled in the wallet. On top of that, an ATSUPACHI round with no new bet for an hour is settled as
// a loss, because that provider never reports a lost bet at all.
const (
	SweepInterval = 5 * time.Second
	maxAge        = 24 * time.Hour
	scanBatch     = 500
	concurrency   = 8
	tickExpiry    = time.Minute
	// Currency is the fallback when neither the record nor the player says.
	Currency = "USD"
	// atsupachiTimeout: a round with no new bet in this long is declared lost.
	atsupachiTimeout = time.Hour
	atsupachiVenCode = "LG_ATSUPACHI"
)

// Flow is the wallet side of the sweeper. *walletflow.Flow implements it.
type Flow interface {
	Confirmer
	WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
	Settle(ctx context.Context, in walletflow.SettleIn) (*walletflow.Balance, error)
	Cancel(ctx context.Context, in walletflow.CancelIn) (*walletflow.Balance, error)
}

// SweepOrders is the order list the callbacks left. *orders.Store implements it.
type SweepOrders interface {
	LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
	List(ctx context.Context, username string) ([]*orders.Info, error)
	OpenBets(ctx context.Context, username, roundID string) ([]*orders.Info, error)
	Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
	UpdateStatusByOrderID(ctx context.Context, userID, orderID string, status int, balanceNew int64) error
}

// TickLock is the cluster lock of a tick. *lock.Locker implements it.
type TickLock interface {
	TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
}

type Sweeper struct {
	client *Client
	state  *State
	q      *sweep.Queue
	flow   Flow
	orders SweepOrders
	tl     TickLock
	cat    func(ctx context.Context, gameCode string) int64
	newID  func() string
	now    func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewSweeper(c *Client, st *State, q *sweep.Queue, f Flow, o SweepOrders, tl TickLock, cat func(ctx context.Context, gameCode string) int64, newID func() string) *Sweeper {
	return &Sweeper{client: c, state: st, q: q, flow: f, orders: o, tl: tl, cat: cat, newID: newID, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *Sweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|lucifergaming] settlement sweeper started, every %v", SweepInterval)
	t := time.NewTicker(SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|lucifergaming] settlement sweeper stopped")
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
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:lucifergaming:settle", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	n, err := s.q.Count(ctx)
	if err != nil {
		logx.Errorf("[sweep|lucifergaming] reading the pending queue size failed: %v", err)
		return
	}
	if n == 0 {
		return
	}
	s.consumeAndSettle(ctx)
	s.dropStale(ctx)
	s.atsupachiTimeouts(ctx)
}

func (s *Sweeper) consumeAndSettle(ctx context.Context) {
	pending, err := s.q.Stale(ctx, math.MaxInt64, scanBatch)
	if err != nil {
		logx.Errorf("[sweep|lucifergaming] scanning the pending queue failed: %v", err)
		return
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	settled := 0
	sem := make(chan struct{}, concurrency)
	for _, pb := range pending {
		wg.Add(1)
		sem <- struct{}{}
		go func(pb sweep.Pending) {
			defer wg.Done()
			defer func() { <-sem }()
			if s.settleBet(ctx, pb) {
				mu.Lock()
				settled++
				mu.Unlock()
			}
		}(pb)
	}
	wg.Wait()
	if settled > 0 {
		logx.Infof("[sweep|lucifergaming] swept: queried=%d settled=%d", len(pending), settled)
	}
}

// settleBet asks for one bet's status and, when the vendor has resolved it, applies the wallet operation. A transient failure, and an
// unsettled status, leave the bet queued for the next tick.
func (s *Sweeper) settleBet(ctx context.Context, pb sweep.Pending) bool {
	lg := logx.WithContext(ctx)
	// Get Bet Records takes the vendor's externalTransactionId, not our betId; a bet queued before the mapping existed has none and is skipped.
	extID, err := s.state.ExternalID(ctx, pb.PlayerID, pb.BetNo)
	if err != nil {
		lg.Infof("[sweep|lucifergaming|u=%s|k=%s] reading the externalTransactionId mapping failed, retried next tick: %v", pb.PlayerID, pb.BetNo, err)
		return false
	}
	if extID == "" {
		lg.Infof("[sweep|lucifergaming|u=%s|k=%s] no externalTransactionId mapping (bet older than the fix), skipped", pb.PlayerID, pb.BetNo)
		return false
	}
	rec, err := s.client.BetRecord(ctx, extID)
	if err != nil {
		lg.Infof("[sweep|lucifergaming|u=%s|k=%s] bet record query failed, retried next tick: %v", pb.PlayerID, pb.BetNo, err)
		return false
	}
	if rec.Status == RecordUnsettled {
		return false
	}

	done := false
	lockErr := s.flow.WithUser(ctx, walletflow.ParseUsername(pb.PlayerID), func(ctx context.Context) error {
		done = s.applyRecord(ctx, pb, rec)
		return nil
	})
	if lockErr != nil {
		lg.Infof("[sweep|lucifergaming|u=%s|k=%s] could not get the player lock, skipped: %v", pb.PlayerID, pb.BetNo, lockErr)
		return false
	}
	return done
}

// applyRecord runs under the player's lock.
func (s *Sweeper) applyRecord(ctx context.Context, pb sweep.Pending, rec *Record) bool {
	lg := logx.WithContext(ctx)
	// Checked again under the lock: a callback may have settled and dequeued this bet while we waited.
	if q, err := s.q.Queued(ctx, pb.PlayerID, []string{pb.BetNo}); err != nil {
		lg.Errorf("[sweep|lucifergaming|u=%s|k=%s] queue re-check failed: %v", pb.PlayerID, pb.BetNo, err)
		return false
	} else if !q[pb.BetNo] {
		return false
	}

	venCode := VenCodeOf(rec.ProviderCode)
	ccy := rec.CurrencyCode
	if ccy == "" {
		ccy = Currency
	}
	var (
		resp   *walletflow.Balance
		err    error
		amount float64
		status int
	)
	switch rec.Status {
	case RecordSettled:
		payout := rec.WinAmount + rec.JackpotAmount
		resp, err = s.flow.Settle(ctx, walletflow.SettleIn{VenCode: venCode, Username: pb.PlayerID, GameKey: rec.GameCode, OrderKey: pb.BetNo, Currency: ccy, Payout: payout})
		amount, status = payout, 3
	case RecordCancelled, RecordRefunded:
		refund := rec.RefundAmount
		if refund <= 0 {
			refund = rec.BetAmount
		}
		resp, err = s.flow.Cancel(ctx, walletflow.CancelIn{VenCode: venCode, Username: pb.PlayerID, GameKey: rec.GameCode, OrderKey: pb.BetNo, Currency: ccy, Refund: refund})
		amount, status = refund, 2
	default:
		lg.Infof("[sweep|lucifergaming|u=%s|k=%s] unknown record status=%d, skipped", pb.PlayerID, pb.BetNo, rec.Status)
		return false
	}
	if err != nil || resp == nil {
		lg.Errorf("[sweep|lucifergaming|u=%s|k=%s] sweep failed, the bet stays queued: status=%d err=%v", pb.PlayerID, pb.BetNo, rec.Status, err)
		return false
	}

	betOrder, _ := s.orders.LastByOrderID(ctx, pb.PlayerID, pb.BetNo)
	if betOrder != nil {
		if err := s.orders.UpdateStatusByOrderID(ctx, pb.PlayerID, pb.BetNo, status, resp.Minor); err != nil {
			lg.Infof("[sweep|lucifergaming|u=%s|k=%s] updating the cached order failed (ignored): %v", pb.PlayerID, pb.BetNo, err)
		}
	}
	// LastIntTransId links the settle to the bet, so the whole append chain closes with it, not just this bet.
	var last string
	if betOrder != nil {
		last = betOrder.IntTransId
	}
	s.orders.Save(ctx, &orders.Info{
		TransId: pb.BetNo, OrderID: pb.BetNo, RoundID: rec.RoundID, UserID: pb.PlayerID, Amount: money.ToMinor(amount), Currency: ccy,
		TransType: "settle", GameKey: rec.GameCode, BalanceNew: resp.Minor, CreateTime: s.now(), Status: status, IntTransId: s.newID(),
		LastIntTransId: last, WalletLogId: strconv.FormatInt(resp.OrderID, 10),
	}, nil, nil, "")

	// The callback path reports the valid bet right after the settle; a bet settled here bypasses it. The record has no turnover field.
	if rec.Status == RecordSettled {
		ConfirmValidBet(ctx, s.flow, s.cat, rec.GameCode, rec.ProviderCode, pb.BetNo, pb.PlayerID, 0, s.chainBetAmt(ctx, pb.PlayerID, rec.RoundID, betOrder, rec.BetAmount))
	}
	if err := s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo); err != nil {
		lg.Errorf("[sweep|lucifergaming|u=%s|k=%s] dequeue failed: %v", pb.PlayerID, pb.BetNo, err)
		return false
	}
	lg.Infof("[sweep|lucifergaming|u=%s|k=%s] swept (status=%d): amount=%.2f balance=%.2f", pb.PlayerID, pb.BetNo, rec.Status, amount, resp.Yuan)
	return true
}

// ChainBetAmt is the stake of the whole append chain rooted at head (the legs a later bet appended onto the order); fallback when there is
// no cached head or the chain totals nothing.
func ChainBetAmt(ctx context.Context, o interface {
	List(ctx context.Context, username string) ([]*orders.Info, error)
}, player, round string, head *orders.Info, fallback float64) float64 {
	if head == nil {
		return fallback
	}
	all, _ := o.List(ctx, player)
	var total int64
	for _, leg := range orders.Chain(all, round, head) {
		if leg != nil {
			total += leg.Amount
		}
	}
	if total == 0 {
		return fallback
	}
	return money.ToYuan(total)
}

func (s *Sweeper) chainBetAmt(ctx context.Context, player, round string, head *orders.Info, fallback float64) float64 {
	return ChainBetAmt(ctx, s.orders, player, round, head, fallback)
}

// dropStale gives up on bets with no result within 24 hours.
func (s *Sweeper) dropStale(ctx context.Context) {
	stale, err := s.q.Stale(ctx, s.now().Add(-maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|lucifergaming] scanning for stale entries failed: %v", err)
		return
	}
	for _, pb := range stale {
		logx.Errorf("[sweep|lucifergaming|u=%s|k=%s] pending bet waited past the maximum age (%v), dropped: queued %s", pb.PlayerID, pb.BetNo, maxAge, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
		if err := s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo); err != nil {
			logx.Errorf("[sweep|lucifergaming|u=%s|k=%s] dropping the entry failed: %v", pb.PlayerID, pb.BetNo, err)
		}
	}
}

// atsupachiTimeouts settles as a loss every ATSUPACHI round that has had no new bet for an hour.
func (s *Sweeper) atsupachiTimeouts(ctx context.Context) {
	stale, err := s.state.StaleRounds(ctx, s.now().Add(-atsupachiTimeout).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|lucifergaming] ATSUPACHI timeout scan failed: %v", err)
		return
	}
	for _, r := range stale {
		_ = s.flow.WithUser(ctx, walletflow.ParseUsername(r.Player), func(ctx context.Context) error {
			s.settleRoundLoss(ctx, r.Player, r.Round)
			return nil
		})
	}
}

// settleRoundLoss settles every bet still open on the round as a loss (payout 0) and clears the round's clock; the caller holds the lock.
func (s *Sweeper) settleRoundLoss(ctx context.Context, player, round string) {
	lg := logx.WithContext(ctx)
	// Re-checked under the lock: a bet or a real settle since the scan would have refreshed or removed the round's activity.
	score, exists, err := s.state.RoundActivity(ctx, player, round)
	if err != nil {
		lg.Errorf("[sweep|lucifergaming|u=%s|k=%s] ATSUPACHI activity re-check failed: %v", player, round, err)
		return
	}
	if !exists {
		return // resolved by a real callback
	}
	if s.now().UnixMilli()-score < atsupachiTimeout.Milliseconds() {
		return // a new bet restarted the countdown
	}
	open, err := s.orders.OpenBets(ctx, player, round)
	if err != nil {
		lg.Errorf("[sweep|lucifergaming|u=%s|k=%s] ATSUPACHI open bet query failed: %v", player, round, err)
		return
	}
	if len(open) == 0 {
		if err := s.state.RemoveRound(ctx, player, round); err != nil {
			lg.Errorf("[sweep|lucifergaming|u=%s|k=%s] ATSUPACHI round removal failed: %v", player, round, err)
		}
		return
	}
	// The bets after the first are appended legs of the head's wallet order: the head settles once with the whole chain's stake, and
	// LastIntTransId closes the legs.
	head := open[0]
	betAmt := s.chainBetAmt(ctx, player, round, head, money.ToYuan(head.Amount))
	resp, err := s.flow.Settle(ctx, walletflow.SettleIn{VenCode: atsupachiVenCode, Username: player, GameKey: head.GameKey, OrderKey: head.OrderID, Currency: head.Currency, Payout: 0})
	if err != nil || resp == nil {
		lg.Errorf("[sweep|lucifergaming|u=%s|k=%s] ATSUPACHI timeout loss failed, kept for the next tick: %v", player, head.OrderID, err)
		return
	}
	if err := s.orders.UpdateStatusByOrderID(ctx, player, head.OrderID, 3, resp.Minor); err != nil {
		lg.Infof("[sweep|lucifergaming|u=%s|k=%s] ATSUPACHI updating the cached order failed (ignored): %v", player, head.OrderID, err)
	}
	s.orders.Save(ctx, &orders.Info{
		TransId: head.OrderID, OrderID: head.OrderID, RoundID: round, UserID: player, Amount: money.ToMinor(betAmt), Currency: head.Currency,
		TransType: "settle", GameKey: head.GameKey, BalanceNew: resp.Minor, CreateTime: s.now(), Status: 3, IntTransId: s.newID(),
		LastIntTransId: head.IntTransId, WalletLogId: strconv.FormatInt(resp.OrderID, 10),
	}, nil, nil, "")
	ConfirmValidBet(ctx, s.flow, s.cat, head.GameKey, "atsupachi", head.OrderID, player, 0, betAmt)
	if err := s.q.Dequeue(ctx, player, head.OrderID); err != nil {
		lg.Errorf("[sweep|lucifergaming|u=%s|k=%s] ATSUPACHI dequeue failed: %v", player, head.OrderID, err)
	}
	lg.Infof("[sweep|lucifergaming|u=%s|k=%s] ATSUPACHI timeout settled as a loss: bet_amt=%.2f balance=%.2f", player, head.OrderID, betAmt, resp.Yuan)
	if err := s.state.RemoveRound(ctx, player, round); err != nil {
		lg.Errorf("[sweep|lucifergaming|u=%s|k=%s] ATSUPACHI round removal failed: %v", player, round, err)
	}
}
