// Package sweep settles bets the vendor never called back about.
//
// A callback that opens a bet queues it (Queue.Enqueue). A Runner ticks every few seconds, asks the
// vendor's Source for rounds settled since a cursor, and settles the queued bets among them through
// the same wallet flow the callbacks use, under the same player lock. A bet still queued after
// MaxAge is dropped with a warning. Only the Source differs per vendor.
//
// It ports the legacy per-vendor sweepers (e.g. service/wallet/xpg/sweeper.go) into one runner.
package sweep

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"

	"github.com/zeromicro/go-zero/core/logx"
)

// Outcome of one settled bet.
type Outcome int

const (
	Won    Outcome = 1
	Lost   Outcome = 2
	Refund Outcome = 3
)

// cacheStatus is the status the cached order gets (legacy values: 3 won, 4 lost, 2 refunded).
func (o Outcome) cacheStatus() int {
	switch o {
	case Won:
		return 3
	case Lost:
		return 4
	}
	return 2
}

// Item is one settled bet. Amounts are yuan; the Source converts from the vendor's scale.
type Item struct {
	BetNo   string
	Outcome Outcome
	Bet     float64
	Credit  float64 // what the player gets back (win amount, stake for a refund, 0 for a loss)
	// Valid is the valid turnover the vendor reports. Nil means the vendor reports none separately: the settle
	// then uses Bet, and a bet already settled is just dropped. Set it only for a vendor whose callback does NOT
	// carry the valid turnover: then a bet already settled by the callback gets it confirmed on its own.
	Valid *float64
	// OrderKey is the wallet order key when it is not BetNo (BetNo is what the queue holds; PP queues a round and
	// the wallet order is the bet that opened it).
	OrderKey string
	// Cancel gives the stake back instead of settling: the vendor reports the round void.
	Cancel bool
	// ValidOnly skips the settle: the vendor's callback always settles this bet (the sweeper only supplies the
	// valid turnover), so paying it from the report would be wrong. Needs Valid.
	ValidOnly bool
	// SettleValid, when set, goes with the settle itself as the order's valid amount (the wallet is told to update it). For a vendor whose
	// report carries the turnover and whose legacy sweeper put it in the settle; unlike Valid it causes no confirm afterwards.
	SettleValid *float64
	// Before and After let a vendor with its own bookkeeping join the settle. Both run under the player lock.
	// Before runs first and may change the item (a vendor that raises the stake to the real bet re-works Credit).
	// After runs once the settle went through, with the balance it returned.
	Before func(ctx context.Context, it *Item)
	After  func(ctx context.Context, it Item, bal *walletflow.Balance)
}

func (it Item) orderKey() string {
	if it.OrderKey != "" {
		return it.OrderKey
	}
	return it.BetNo
}

func (it Item) valid() float64 {
	if it.Valid != nil {
		return max(*it.Valid, 0)
	}
	return it.Bet
}

// Round is a settled round of one player's bets.
type Round struct {
	PlayerID string // the id the callback queued the bets under (a platform account name such as "user7")
	RoundNo  string
	GameKey  string // the vendor's game key, as the callback sent it
	Items    []Item
}

// Source is the only vendor-specific part.
type Source interface {
	Name() string    // lower-case tag for Redis keys, locks and logs, e.g. "xpg"
	VenCode() string // wallet vendor code, e.g. "XPG"
	// Fetch returns the rounds settled since cursor (unix seconds) and the cursor to continue from.
	Fetch(ctx context.Context, cursor int64) (rounds []Round, next int64, err error)
}

// The runner's sockets. *walletflow.Flow, *orders.Store and *lock.Locker implement them.
type (
	Settler interface {
		WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
		Settle(ctx context.Context, in walletflow.SettleIn) (*walletflow.Balance, error)
		ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
		Cancel(ctx context.Context, in walletflow.CancelIn) (*walletflow.Balance, error)
	}
	OrderCache interface {
		UpdateStatus(ctx context.Context, userID, transID string, status int, balanceNew int64) error
	}
	TickLock interface {
		TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
	}
)

var (
	_ Settler    = (*walletflow.Flow)(nil)
	_ OrderCache = (*orders.Store)(nil)
)

type Option func(*Runner)

func WithInterval(d time.Duration) Option { return func(r *Runner) { r.interval = d } }
func WithMaxAge(d time.Duration) Option   { return func(r *Runner) { r.maxAge = d } }
func WithConcurrency(n int) Option        { return func(r *Runner) { r.workers = n } }
func WithOverlap(d time.Duration) Option  { return func(r *Runner) { r.overlap = d } }
func WithCurrency(c string) Option        { return func(r *Runner) { r.currency = c } }

// Runner implements service.Service, so it runs inside the service group and stops with it.
type Runner struct {
	src Source
	q   *Queue
	st  Settler
	oc  OrderCache
	tl  TickLock
	tag string
	now func() time.Time

	interval, maxAge, overlap time.Duration
	workers                   int
	currency                  string // fallback when the player's currency is unknown

	cancel context.CancelFunc
	done   chan struct{}
}

const (
	scanBatch  = 500
	tickExpiry = 3 * time.Minute // ponytail: no renewal; a tick longer than this may overlap, add a heartbeat if it ever does
)

func NewRunner(src Source, q *Queue, st Settler, oc OrderCache, tl TickLock, opts ...Option) *Runner {
	r := &Runner{
		src: src, q: q, st: st, oc: oc, tl: tl, now: time.Now, tag: "[sweep|" + src.Name() + "]",
		interval: 5 * time.Second, maxAge: 24 * time.Hour, overlap: 2 * time.Second, workers: 8, currency: "USD",
		done: make(chan struct{}),
	}
	for _, o := range opts {
		o(r)
	}
	if r.workers < 1 {
		r.workers = 1
	}
	return r
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (r *Runner) Start() {
	defer close(r.done)
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	defer cancel()
	logx.Infof("%s started, every %v", r.tag, r.interval)
	t := time.NewTicker(r.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Infof("%s stopped", r.tag)
			return
		case <-t.C:
			r.Tick(ctx)
		}
	}
}

// Stop ends the loop and waits for a running tick to finish.
func (r *Runner) Stop() {
	if r.cancel != nil {
		r.cancel()
		<-r.done
	}
}

// Tick runs one sweep (exported for tests and manual runs). Only one instance of the cluster gets
// the tick lock; the others skip the round.
func (r *Runner) Tick(ctx context.Context) {
	unlock, ok := r.tl.TryLock(ctx, "rs:gc:sweep:"+r.src.Name()+":settle", tickExpiry)
	if !ok {
		return
	}
	defer unlock()

	n, err := r.q.Count(ctx)
	if err != nil {
		logx.Errorf("%s reading the queue failed: %v", r.tag, err)
		return
	}
	if n == 0 {
		return
	}
	r.consume(ctx)
	r.dropStale(ctx)
}

func (r *Runner) consume(ctx context.Context) {
	cursor, err := r.q.Cursor(ctx)
	if err != nil {
		logx.Errorf("%s reading the cursor failed: %v", r.tag, err)
		return
	}
	if cursor == 0 {
		cursor = r.bootstrap(ctx)
	}
	rounds, next, err := r.src.Fetch(ctx, cursor)
	if err != nil {
		logx.Errorf("%s fetching settled rounds failed, cursor stays: %v", r.tag, err)
		return
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		settled int
		sem     = make(chan struct{}, r.workers)
	)
	for i := range rounds {
		wg.Add(1)
		sem <- struct{}{}
		go func(rd *Round) {
			defer wg.Done()
			defer func() { <-sem }()
			if r.settleRound(ctx, rd) {
				mu.Lock()
				settled++
				mu.Unlock()
			}
		}(&rounds[i])
	}
	wg.Wait()

	// Step back a little so a round that landed late on the vendor side is seen again; the queue check
	// makes the repeat harmless. Never go backwards.
	save := max(next-int64(r.overlap/time.Second), cursor)
	if err := r.q.SetCursor(ctx, save); err != nil {
		logx.Errorf("%s saving the cursor failed: %v", r.tag, err)
	}
	if len(rounds) > 0 {
		logx.Infof("%s rounds=%d settled=%d cursor %d->%d", r.tag, len(rounds), settled, cursor, save)
	}
}

// bootstrap picks a starting cursor when none is saved: just before the oldest queued bet, but never
// further back than maxAge; with nothing queued, now.
func (r *Runner) bootstrap(ctx context.Context) int64 {
	now := r.now().Unix()
	ms, ok, err := r.q.EarliestMs(ctx)
	if err != nil || !ok {
		return now
	}
	return max(ms/1000-int64(r.overlap/time.Second), now-int64(r.maxAge/time.Second))
}

// settleRound settles the still-queued bets of one round. It reports whether it settled any. A failure
// leaves the remaining bets queued for the next tick.
func (r *Runner) settleRound(ctx context.Context, rd *Round) bool {
	if len(rd.Items) == 0 {
		return false
	}
	userID := walletflow.ParseUsername(rd.PlayerID)
	if userID == 0 {
		logx.Errorf("%s[u=%s|k=%s] cannot read the player id, skipped", r.tag, rd.PlayerID, rd.RoundNo)
		return false
	}
	betNos := make([]string, len(rd.Items))
	for i, it := range rd.Items {
		betNos[i] = it.BetNo
	}
	// Cheap check before taking the lock: most rounds in the stream are not ours.
	if q, err := r.q.Queued(ctx, rd.PlayerID, betNos); err != nil || len(q) == 0 {
		if err != nil {
			logx.Errorf("%s[u=%s|k=%s] queue check failed: %v", r.tag, rd.PlayerID, rd.RoundNo, err)
		}
		return false
	}

	did := false
	err := r.st.WithUser(ctx, userID, func(ctx context.Context) error {
		// Re-check under the lock: a callback may have settled it meanwhile.
		queued, err := r.q.Queued(ctx, rd.PlayerID, betNos)
		if err != nil {
			return err
		}
		for _, it := range rd.Items {
			if !queued[it.BetNo] {
				continue
			}
			if it.ValidOnly { // the callback already settled it; only the valid turnover is missing
				if err := r.confirm(ctx, rd, it); err != nil {
					return err
				}
			} else if err := r.settle(ctx, rd, it, &did); err != nil {
				return err
			}
			if derr := r.q.Dequeue(ctx, rd.PlayerID, it.BetNo); derr != nil {
				return fmt.Errorf("dequeue %s: %w", it.BetNo, derr)
			}
		}
		return nil
	})
	if err != nil {
		logx.Errorf("%s[u=%s|k=%s] round skipped, bets stay queued: %v", r.tag, rd.PlayerID, rd.RoundNo, err)
	}
	return did
}

// settle pays one bet the vendor reports finished. A bet the wallet says is settled already goes on to confirm.
func (r *Runner) settle(ctx context.Context, rd *Round, it Item, did *bool) error {
	if it.Before != nil {
		it.Before(ctx, &it)
	}
	if it.Cancel {
		return r.void(ctx, rd, it, did)
	}
	in := walletflow.SettleIn{
		VenCode: r.src.VenCode(), Username: rd.PlayerID, GameKey: rd.GameKey, OrderKey: it.orderKey(),
		Currency: r.currency, Payout: it.Credit, Valid: it.valid(),
	}
	if it.SettleValid != nil {
		in.Valid, in.UpdateValid = *it.SettleValid, true
	}
	bal, err := r.st.Settle(ctx, in)
	switch {
	case err == nil:
		if cerr := r.oc.UpdateStatus(ctx, rd.PlayerID, it.BetNo, it.Outcome.cacheStatus(), bal.Minor); cerr != nil {
			logx.Errorf("%s[u=%s|k=%s] updating the cached order failed (ignored): %v", r.tag, rd.PlayerID, it.BetNo, cerr)
		}
		*did = true
		if it.After != nil {
			it.After(ctx, it, bal)
		}
		logx.Infof("%s[u=%s|k=%s] settled round=%s bet=%.2f credit=%.2f", r.tag, rd.PlayerID, it.BetNo, rd.RoundNo, it.Bet, it.Credit)
		// A vendor that reports the valid turnover (Valid set) has it confirmed right after the settle, as its own
		// callback does. A failure leaves the bet queued; the retry finds it settled and goes straight to confirm.
		if it.Valid != nil {
			return r.confirm(ctx, rd, it)
		}
		return nil
	case errors.Is(err, wallet.ErrInvalidOrderStatus):
		// Settled already (the vendor's callback got there first): nothing to pay.
		return r.confirm(ctx, rd, it)
	default:
		return fmt.Errorf("settle %s: %w", it.BetNo, err)
	}
}

// void gives a void round's stake back. A wallet that says the order is not open any more (a callback got
// there first) is not an error: there is nothing left to do.
func (r *Runner) void(ctx context.Context, rd *Round, it Item, did *bool) error {
	bal, err := r.st.Cancel(ctx, walletflow.CancelIn{
		VenCode: r.src.VenCode(), Username: rd.PlayerID, GameKey: rd.GameKey, OrderKey: it.orderKey(), Currency: r.currency, Refund: it.Bet,
	})
	switch {
	case err == nil:
		if cerr := r.oc.UpdateStatus(ctx, rd.PlayerID, it.BetNo, 2, bal.Minor); cerr != nil {
			logx.Errorf("%s[u=%s|k=%s] updating the cached order failed (ignored): %v", r.tag, rd.PlayerID, it.BetNo, cerr)
		}
		*did = true
		if it.After != nil {
			it.After(ctx, it, bal)
		}
		logx.Infof("%s[u=%s|k=%s] cancelled round=%s stake=%.2f", r.tag, rd.PlayerID, it.BetNo, rd.RoundNo, it.Bet)
		return nil
	case errors.Is(err, wallet.ErrInvalidOrderStatus):
		logx.Infof("%s[u=%s|k=%s] already closed in the wallet", r.tag, rd.PlayerID, it.BetNo)
		return nil
	default:
		return fmt.Errorf("cancel %s: %w", it.BetNo, err)
	}
}

// confirm records the vendor's valid turnover on a settled bet, if the vendor's report is where it comes from
// (Valid set); a vendor whose callback already carried it leaves Valid nil and there is nothing to add.
func (r *Runner) confirm(ctx context.Context, rd *Round, it Item) error {
	if it.Valid == nil {
		logx.Infof("%s[u=%s|k=%s] already settled in the wallet", r.tag, rd.PlayerID, it.BetNo)
		return nil
	}
	switch cerr := r.st.ConfirmValid(ctx, walletflow.ConfirmIn{
		VenCode: r.src.VenCode(), Username: rd.PlayerID, GameKey: rd.GameKey, OrderKey: it.BetNo, Valid: it.valid(),
		BetCap: it.Bet, // the wallet refuses a valid amount above the stake
	}); {
	case cerr == nil:
		logx.Infof("%s[u=%s|k=%s] valid=%.2f confirmed", r.tag, rd.PlayerID, it.BetNo, it.valid())
		return nil
	case isBiz(cerr):
		// The wallet looked at it and said no (e.g. a different valid amount is already recorded). Retrying cannot
		// change that, so stop tracking the bet instead of looping on it.
		logx.Errorf("%s[u=%s|k=%s] wallet refused the valid amount, dropped: %v", r.tag, rd.PlayerID, it.BetNo, cerr)
		return nil
	default: // the wallet could not be reached: try again next tick
		return fmt.Errorf("confirm valid %s: %w", it.BetNo, cerr)
	}
}

func isBiz(err error) bool {
	var be *wallet.BizError
	return errors.As(err, &be)
}

// dropStale removes bets that stayed queued past maxAge: the vendor never reported them.
func (r *Runner) dropStale(ctx context.Context) {
	stale, err := r.q.Stale(ctx, r.now().Add(-r.maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("%s stale scan failed: %v", r.tag, err)
		return
	}
	for _, p := range stale {
		logx.Errorf("%s[u=%s|k=%s] still unsettled after %v, dropped from the queue (queued %s)",
			r.tag, p.PlayerID, p.BetNo, r.maxAge, time.UnixMilli(p.EnqueuedAtMs).Format(time.RFC3339))
		if err := r.q.Dequeue(ctx, p.PlayerID, p.BetNo); err != nil {
			logx.Errorf("%s[u=%s|k=%s] dequeue failed: %v", r.tag, p.PlayerID, p.BetNo, err)
		}
	}
}
