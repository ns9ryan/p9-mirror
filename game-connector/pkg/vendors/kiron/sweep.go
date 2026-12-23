package kiron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// The safety net for rounds whose deposit or rollback never reached us (or failed on our side and QT stopped retrying). Every bet
// queues its round (wallet:kiron:pending, the legacy key). For a queued round older than MinAge that still has an open bet, the
// sweeper asks QT for the round (GET /v1/game-rounds):
//
//   - COMPLETED: settle the open bets so the round's total payout equals QT's totalPayout
//   - FAILED:    roll back any payout booked, then cancel the bets
//   - PENDING:   wait; after MaxAge it is logged as abnormal and dropped
//
// QT is asked once per player per tick, so this is not the generic sweep.Runner (which reads a feed with a cursor).
const (
	SweepInterval = 15 * time.Second
	MinAge        = 5 * time.Minute // gives QT's own callback retries a head start
	MaxAge        = 24 * time.Hour
	lookbackPad   = 2 * time.Minute
	scanBatch     = 500
	tickExpiry    = 3 * time.Minute

	// PendingKey and CursorKey are the legacy Redis keys; the cursor is unused (QT is asked per player), the key only keeps the
	// queue's shape.
	PendingKey = "wallet:kiron:pending"
	CursorKey  = "wallet:kiron:cursor"
)

// The sockets of the sweeper. *walletflow.Flow, *orders.Store and *lock.Locker implement them.
type (
	Settler interface {
		WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
		Settle(ctx context.Context, in walletflow.SettleIn) (*walletflow.Balance, error)
		Cancel(ctx context.Context, in walletflow.CancelIn) (*walletflow.Balance, error)
		Rollback(ctx context.Context, in walletflow.RollbackIn) (*walletflow.Balance, error)
		ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
	}
	BetOrders interface {
		List(ctx context.Context, username string) ([]*orders.Info, error)
		LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
		Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
	}
	TickLock interface {
		TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
	}
)

var _ Settler = (*walletflow.Flow)(nil)

type Sweeper struct {
	cfg   *vendorcfg.Store
	state *State
	http  call.HTTPDoer
	q     *sweep.Queue
	w     Settler
	o     BetOrders
	tl    TickLock
	newID func() string
	now   func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewSweeper(cfg *vendorcfg.Store, st *State, h call.HTTPDoer, q *sweep.Queue, w Settler, o BetOrders, tl TickLock, newID func() string) *Sweeper {
	return &Sweeper{cfg: cfg, state: st, http: h, q: q, w: w, o: o, tl: tl, newID: newID, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *Sweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|kiron] started, every %v", SweepInterval)
	t := time.NewTicker(SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|kiron] stopped")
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
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:kiron:settle", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	s.sweep(ctx)
}

func units(f float64) int64 { return money.ToMinor(f) }
func yuan(u int64) float64  { return money.ToYuan(u) }

// kbet is one bet of a round with the latest record of its order (Status 1 open, 2 cancelled, 3 settled).
type kbet struct{ bet, latest *orders.Info }

func (b kbet) gameKey() string {
	if b.bet.GameKey != "" {
		return b.bet.GameKey
	}
	return b.bet.GameID
}

// loadBets returns the player's bets of a round, earliest first.
func (s *Sweeper) loadBets(ctx context.Context, user, round string) []kbet {
	all, _ := s.o.List(ctx, user)
	seen := map[string]bool{}
	var out []kbet
	for _, o := range all {
		if o == nil || o.RoundID != round || o.TransType != "bet" || seen[o.TransId] {
			continue
		}
		seen[o.TransId] = true
		l, _ := s.o.LastByOrderID(ctx, user, o.TransId)
		if l == nil {
			l = o
		}
		out = append(out, kbet{o, l})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].bet.CreateTime.Before(out[j].bet.CreateTime) })
	return out
}

func hasOpen(bets []kbet) bool {
	for _, b := range bets {
		if b.latest.Status == orders.StatusOpen {
			return true
		}
	}
	return false
}

func (s *Sweeper) sweep(ctx context.Context) {
	now := s.now()
	pending, err := s.q.Stale(ctx, now.Add(-MinAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|kiron] %v", err)
		return
	}
	// the rounds that still have an open bet, grouped per player so QT is asked once per player per tick
	byPlayer := map[string][]sweep.Pending{}
	oldest := map[string]int64{}
	for _, pb := range pending {
		if now.Sub(time.UnixMilli(pb.EnqueuedAtMs)) > MaxAge {
			logx.Infof("[sweep|kiron|u=%s|k=%s] still not finished after %v, marked abnormal and dropped: queued %s",
				pb.PlayerID, pb.BetNo, MaxAge, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
			_ = s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo)
			continue
		}
		if !hasOpen(s.loadBets(ctx, pb.PlayerID, pb.BetNo)) {
			_ = s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo) // the callbacks finished it
			continue
		}
		byPlayer[pb.PlayerID] = append(byPlayer[pb.PlayerID], pb)
		if o, ok := oldest[pb.PlayerID]; !ok || pb.EnqueuedAtMs < o {
			oldest[pb.PlayerID] = pb.EnqueuedAtMs
		}
	}

	for player, list := range byPlayer {
		rounds, err := s.fetchRounds(ctx, player, time.UnixMilli(oldest[player]).Add(-lookbackPad), now)
		if err != nil {
			logx.Infof("[sweep|kiron|u=%s] asking QT for the game rounds failed, retried next tick: %v", player, err)
			continue
		}
		byID := make(map[string]round, len(rounds))
		for _, r := range rounds {
			byID[r.ID] = r
		}
		for _, pb := range list {
			r, ok := byID[pb.BetNo]
			if !ok {
				continue // QT does not list it (yet); the maximum age cleans up
			}
			switch strings.ToUpper(r.Status) {
			case "COMPLETED":
				s.settleRound(ctx, pb, r)
			case "FAILED":
				s.cancelRound(ctx, pb, r)
			}
		}
	}
}

// locked runs fn under the player's wallet lock, shared with the callbacks.
func (s *Sweeper) locked(ctx context.Context, user, round string, fn func(ctx context.Context)) {
	err := s.w.WithUser(ctx, walletflow.ParseUsername(user), func(ctx context.Context) error {
		fn(ctx)
		return nil
	})
	if err != nil {
		logx.Infof("[sweep|kiron|u=%s|k=%s] could not get the player lock, skipped: %v", user, round, err)
	}
}

func (s *Sweeper) settleRound(ctx context.Context, pb sweep.Pending, r round) {
	user, rid := pb.PlayerID, pb.BetNo
	s.locked(ctx, user, rid, func(ctx context.Context) {
		// a callback may have landed while this waited for QT or the lock
		bets := s.loadBets(ctx, user, rid)
		if !hasOpen(bets) {
			_ = s.q.Dequeue(ctx, user, rid)
			return
		}
		target, err := strconv.ParseFloat(r.TotalPayout, 64)
		if err != nil {
			logx.Errorf("[sweep|kiron|u=%s|k=%s] QT totalPayout cannot be read %q: %v", user, rid, r.TotalPayout, err)
			return
		}
		// the payout already booked on the round's settled bets; the open bets get the rest, all of it on the first
		paid := 0.0
		for _, b := range bets {
			if b.latest.Status == orders.StatusSettled {
				paid += yuan(b.latest.Amount)
			}
		}
		diff := yuan(units(target) - units(paid))
		if diff < 0 {
			logx.Errorf("[sweep|kiron|u=%s|k=%s] paid %.4f is more than QT totalPayout %.4f: nothing is taken back, the open bets are settled at 0, check by hand", user, rid, paid, target)
			diff = 0
		}
		failed, first := false, true
		for _, b := range bets {
			if b.latest.Status != orders.StatusOpen {
				continue
			}
			pay := 0.0
			if first {
				pay, first = diff, false
			}
			stake := yuan(b.bet.Amount)
			ccy := b.latest.Currency
			if ccy == "" {
				ccy = b.bet.Currency
			}
			settled, err := s.w.Settle(ctx, walletflow.SettleIn{VenCode: Code, Username: user, GameKey: b.gameKey(), OrderKey: b.bet.TransId, Currency: ccy, Payout: pay})
			if errors.Is(err, wallet.ErrInvalidOrderStatus) {
				continue // settled elsewhere
			}
			if err != nil {
				logx.Errorf("[sweep|kiron|u=%s|k=%s] settle failed bet=%s, the round stays queued for the next tick: %v", user, rid, b.bet.TransId, err)
				failed = true
				continue
			}
			if err := s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: user, GameKey: b.gameKey(), OrderKey: b.bet.TransId, Valid: stake}); err != nil {
				logx.Infof("[sweep|kiron|u=%s|k=%s] confirm valid bet=%s failed: %v", user, rid, b.bet.TransId, err)
			}
			s.saveRecord(ctx, user, rid, b, ccy, "settle", orders.StatusSettled, pay, settled, r)
			logx.Infof("[sweep|kiron|u=%s|k=%s] settled bet=%s stake=%.4f payout=%.4f balance=%.4f", user, rid, b.bet.TransId, stake, pay, settled.Yuan)
		}
		if !failed {
			_ = s.q.Dequeue(ctx, user, rid)
		}
	})
}

// cancelRound handles a FAILED QT round: a payout already booked is rolled back first (a cancel alone leaves the settle fields
// stale), then every bet is cancelled with its stake.
func (s *Sweeper) cancelRound(ctx context.Context, pb sweep.Pending, r round) {
	user, rid := pb.PlayerID, pb.BetNo
	s.locked(ctx, user, rid, func(ctx context.Context) {
		bets := s.loadBets(ctx, user, rid)
		if !hasOpen(bets) {
			_ = s.q.Dequeue(ctx, user, rid)
			return
		}
		failed := false
		for _, b := range bets {
			if b.latest.Status == orders.StatusCancelled {
				continue
			}
			stake := yuan(b.bet.Amount)
			ccy := b.latest.Currency
			if ccy == "" {
				ccy = b.bet.Currency
			}
			if b.latest.Status == orders.StatusSettled {
				if _, err := s.w.Rollback(ctx, walletflow.RollbackIn{VenCode: Code, Username: user, GameKey: b.gameKey(), OrderKey: b.bet.TransId, Currency: ccy, Amount: yuan(b.latest.Amount)}); err != nil && !errors.Is(err, wallet.ErrInvalidOrderStatus) {
					logx.Errorf("[sweep|kiron|u=%s|k=%s] rolling back the payout of the FAILED round failed bet=%s, retried next tick: %v", user, rid, b.bet.TransId, err)
					failed = true
					continue
				}
			}
			cancelled, err := s.w.Cancel(ctx, walletflow.CancelIn{VenCode: Code, Username: user, GameKey: b.gameKey(), OrderKey: b.bet.TransId, Currency: ccy, Refund: stake})
			if errors.Is(err, wallet.ErrInvalidOrderStatus) {
				continue // cancelled elsewhere
			}
			if err != nil {
				logx.Errorf("[sweep|kiron|u=%s|k=%s] cancelling the FAILED round failed bet=%s, retried next tick: %v", user, rid, b.bet.TransId, err)
				failed = true
				continue
			}
			s.saveRecord(ctx, user, rid, b, ccy, "rollback", orders.StatusCancelled, stake, cancelled, r)
			logx.Infof("[sweep|kiron|u=%s|k=%s] FAILED round cancelled bet=%s refund=%.4f balance=%.4f", user, rid, b.bet.TransId, stake, cancelled.Yuan)
		}
		if !failed {
			_ = s.q.Dequeue(ctx, user, rid)
		}
	})
}

// saveRecord books the audit and lookup record of a sweeper action; OrderID is the bet's txnId, so the callbacks' latest-by-order
// lookup sees the new state.
func (s *Sweeper) saveRecord(ctx context.Context, user, rid string, b kbet, ccy, transType string, status int, amount float64, bal *walletflow.Balance, raw round) {
	s.o.Save(ctx, &orders.Info{
		TransId: "sweep|" + b.bet.TransId, OrderID: b.bet.TransId, RoundID: rid, UserID: user,
		GameID: b.gameKey(), GameKey: b.gameKey(), Amount: units(amount), Currency: ccy, TransType: transType,
		BalanceNew: bal.Minor, CreateTime: s.now(), Status: status,
		IntTransId: s.newID(), WalletLogId: strconv.FormatInt(bal.OrderID, 10),
	}, raw, nil, "")
}

// round is one item of QT's GET /v1/game-rounds (doc 8.4). id is the roundId QT sends in the wallet callbacks; the amounts are
// decimal strings in the round currency.
type round struct {
	ID          string `json:"id"`
	Status      string `json:"status"` // COMPLETED | PENDING | FAILED
	TotalBet    string `json:"totalBet"`
	TotalPayout string `json:"totalPayout"`
	Currency    string `json:"currency"`
	PlayerID    string `json:"playerId"`
}

// QT search times default to CST (Asia/Shanghai).
var cst = time.FixedZone("CST", 8*3600)

// fetchRounds lists the player's QT game rounds initiated in [from, to].
//
// ponytail: one page of up to 1000 rounds (the API maximum), no pagination: a player does not start that many rounds inside one
// sweep window.
func (s *Sweeper) fetchRounds(ctx context.Context, player string, from, to time.Time) ([]round, error) {
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" || cfg.Username == "" || cfg.Password == "" {
		return nil, errors.New("kiron: base_api_url / username / password not configured")
	}
	base := strings.TrimRight(cfg.BaseAPIURL, "/")
	q := url.Values{
		"playerId": {player},
		"from":     {from.In(cst).Format("2006-01-02T15:04:05")},
		"to":       {to.In(cst).Format("2006-01-02T15:04:05")},
		"size":     {"1000"},
	}
	endpoint := base + "/v1/game-rounds?" + q.Encode()
	for attempt := 0; ; attempt++ {
		token, err := accessToken(ctx, s.state, s.http, cfg, base, attempt > 0)
		if err != nil {
			return nil, err
		}
		status, body, err := call.Do(ctx, s.http, http.MethodGet, endpoint, nil, map[string]string{
			"Authorization": "Bearer " + token,
			"Accept":        "application/json",
			"Time-Zone":     "Asia/Shanghai",
		})
		if err != nil {
			return nil, fmt.Errorf("game-rounds: %w", err)
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			_ = s.state.kv.Del(ctx, accessTokenKey) // an expired token: fetch a new one and retry once
			continue
		}
		if status < 200 || status > 299 {
			return nil, fmt.Errorf("game-rounds: http status %d", status)
		}
		var rsp struct {
			Items []round `json:"items"`
		}
		if err := json.Unmarshal(body, &rsp); err != nil {
			return nil, fmt.Errorf("game-rounds parse: %w", err)
		}
		return rsp.Items, nil
	}
}
