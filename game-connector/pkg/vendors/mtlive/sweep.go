package mtlive

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"

	"github.com/zeromicro/go-zero/core/logx"
)

// MT Live sends a Bet and a BetResult per bet, but valid_money is a signed number per bet: the true valid bet of a round is only
// the sum of its legs, taken as an absolute value per market. ConfirmValid is write-once, so the callbacks only record each leg in
// the round's state and push the round's due time out; this sweeper looks for rounds whose due time has come, and once the whole
// round is in (or it has waited too long) shares the valid bet out over the legs and confirms them one by one.
//
// This is not the generic sweep.Runner: there is no vendor report to read, only the rounds the callbacks left.
const (
	// SweepInterval is how often the queue of due rounds is looked at.
	SweepInterval = 5 * time.Second
	// retryMs is the short wait before a round whose confirm failed is tried again.
	retryMs = 30_000
	// maxRoundAgeMs is how long after first seen a round may stay incomplete: after it the settled legs are confirmed and the round
	// is dropped.
	maxRoundAgeMs = 10 * 60 * 1000
	scanBatch     = 500
	tickExpiry    = 3 * time.Minute

	// allocScale rounds the shares to 4 places, the wallet's precision.
	allocScale = 10000

	// lockName is the cluster lock of a tick (the legacy name, so the old and the new gateway agree).
	lockName = "rs:gc:sweep:mtlive:vb"
)

// The sockets of the sweeper. *walletflow.Flow and *lock.Locker implement them.
type (
	Settler interface {
		WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
		ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
	}
	TickLock interface {
		TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
	}
)

var _ Settler = (*walletflow.Flow)(nil)

type Sweeper struct {
	st  *State
	w   Settler
	tl  TickLock
	now func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewSweeper(st *State, w Settler, tl TickLock) *Sweeper {
	return &Sweeper{st: st, w: w, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *Sweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|mtlive] started, every %v", SweepInterval)
	t := time.NewTicker(SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|mtlive] stopped")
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

// Tick runs one sweep (exported for tests). Only one instance of the cluster gets the tick lock.
func (s *Sweeper) Tick(ctx context.Context) {
	unlock, ok := s.tl.TryLock(ctx, lockName, tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	due, err := s.st.due(ctx, s.now().UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|mtlive] scanning the queue of due rounds failed: %v", err)
		return
	}
	for _, d := range due {
		s.processRound(ctx, d.player, d.round)
	}
}

type dueRound struct{ player, round string }

// due lists the rounds whose due time has come (score <= nowMs). Members that do not parse are skipped.
func (s *State) due(ctx context.Context, nowMs int64, limit int) ([]dueRound, error) {
	if limit <= 0 {
		limit = 500
	}
	ps, err := s.rds.ZrangebyscoreWithScoresAndLimitCtx(ctx, pendingKey, 0, nowMs, 0, limit)
	if err != nil {
		return nil, err
	}
	var out []dueRound
	for _, p := range ps {
		player, round, ok := strings.Cut(p.Key, "|")
		if !ok {
			continue
		}
		out = append(out, dueRound{player: player, round: round})
	}
	return out, nil
}

// finish takes a round out of the queue and drops its state.
func (s *State) finish(ctx context.Context, player, round string) {
	_, _ = s.rds.ZremCtx(ctx, pendingKey, player+"|"+round)
	_, _ = s.rds.DelCtx(ctx, roundKey(player, round))
}

func (s *Sweeper) processRound(ctx context.Context, player, round string) {
	err := s.w.WithUser(ctx, walletflow.ParseUsername(player), func(ctx context.Context) error {
		s.round(ctx, player, round)
		return nil
	})
	if err != nil {
		logx.Errorf("[sweep|mtlive|u=%s|k=%s] could not get the player lock, skipped: %v", player, round, err)
	}
}

func (s *Sweeper) round(ctx context.Context, player, round string) {
	r := s.st.Round(ctx, player, round)
	if len(r.Legs) == 0 {
		s.st.finish(ctx, player, round)
		return
	}
	allSettled := true
	var unsettled []string
	for sn, l := range r.Legs {
		if !l.Settled {
			allSettled = false
			unsettled = append(unsettled, sn)
		}
	}
	nowMs := s.now().UnixMilli()
	expired := nowMs-r.FirstSeenMs >= maxRoundAgeMs

	if !allSettled && !expired {
		// still filling: wait for the next leg
		_ = s.st.armFlush(ctx, player, round, nowMs+flushGraceMs)
		return
	}
	if !allSettled {
		sort.Strings(unsettled)
		logx.Errorf("[sweep|mtlive|u=%s|k=%s] round is not complete, confirmed anyway, unsettled legs: %s", player, round, strings.Join(unsettled, ","))
	}

	alloc := AllocateRoundValid(r.Legs)
	failed := false
	for sn, want := range alloc {
		leg := r.Legs[sn]
		if leg == nil || (leg.Confirmed && leg.Applied == want) {
			continue
		}
		if err := s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: player, GameKey: leg.Game, OrderKey: sn, Valid: want}); err != nil {
			failed = true
			logx.Errorf("[sweep|mtlive|u=%s|k=%s] confirm valid failed sn=%s valid=%.4f: %v", player, round, sn, want, err)
			continue
		}
		leg.Applied = want
		leg.Confirmed = true
		logx.Infof("[sweep|mtlive|u=%s|k=%s] valid bet confirmed sn=%s valid=%.4f", player, round, sn, want)
	}
	_ = s.st.saveRound(ctx, player, round, r)

	if failed && !expired {
		_ = s.st.armFlush(ctx, player, round, s.now().UnixMilli()+retryMs)
		return
	}
	// done, or given up after the maximum age
	s.st.finish(ctx, player, round)
}

// market groups the play codes that share one outcome market, so opposing bets net. MT numbers codes <game><market><side>:
// BAC 1101 banker / 1102 player / 1103 tie -> "110", 1111 banker odd / 1112 banker even -> "111", 1141 big / 1142 small -> "114";
// DT 2101 dragon / 2102 tiger -> "210"; sic bo 5101 big / 5102 small -> "510". Legs recorded before the play code was kept share
// the "" group, which degrades to netting the whole round: correct enough, and only during a rollout.
func market(playCode string) string {
	// the no-commission banker bet pays at another rate but hedges against the player bet; MT numbers it 1191, which the prefix
	// would strand in a market of its own
	if playCode == "1191" {
		return "110"
	}
	if len(playCode) >= 3 {
		return playCode[:3]
	}
	return playCode
}

// AllocateRoundValid shares a round's true turnover out over its settled, non-void legs.
//
// Legs are grouped by the outcome market of their play code (see market). Within a market opposing bets carry opposite-signed
// valid_money, so the market's real turnover is |sum of valid_money|. That amount is poured over the legs that actually carried
// turnover (|valid_money| > 0): largest stake first, each leg capped at its own stake, the rest spilling into the next. A market
// that nets to 0 (a fully hedged pair) gives each of its legs 0, even the one with the largest stake.
//
// This is decided by what was bet, not by the order the callbacks came in. Every share is in [0, the leg's stake], so it cannot
// trip the wallet service's valid_amount >= 0 and valid_amount <= trans_amount guards. Only settled, non-void legs appear in the
// result.
func AllocateRoundValid(legs map[string]*Leg) map[string]float64 {
	type leg struct {
		sn  string
		bet float64
	}
	const eps = 0.5 / allocScale

	alloc := make(map[string]float64, len(legs))
	byMarket := make(map[string][]string, len(legs))
	net := make(map[string]float64, len(legs))
	for sn, l := range legs {
		if l == nil || !l.Settled || l.Void {
			continue
		}
		alloc[sn] = 0
		m := market(l.Play)
		byMarket[m] = append(byMarket[m], sn)
		net[m] += l.Valid
	}

	for m, sns := range byMarket {
		targets := make([]leg, 0, len(sns))
		for _, sn := range sns {
			if math.Abs(legs[sn].Valid) > eps {
				targets = append(targets, leg{sn: sn, bet: legs[sn].Bet})
			}
		}
		// largest stake first; the bet_sn breaks a tie so a retry allocates the same way
		sort.Slice(targets, func(i, j int) bool {
			if targets[i].bet != targets[j].bet {
				return targets[i].bet > targets[j].bet
			}
			return targets[i].sn < targets[j].sn
		})

		remaining := math.Abs(net[m])
		for _, l := range targets {
			give := math.Min(remaining, l.bet)
			if give < 0 {
				give = 0
			}
			alloc[l.sn] = math.Round(give*allocScale) / allocScale
			remaining -= give
		}
	}
	return alloc
}
