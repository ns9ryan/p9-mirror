package dragongaming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// A round whose closing Credit (round_end_state = true) never came is reconciled against Dragon Gaming's GameHistory() report. A
// Debit queues the round (wallet:dragongaming:settle:pending, the legacy key, member player|round); the closing Credit takes it out.
//
// There is no feed of settled rounds to read with a cursor (the report is per player and only the most recent 100 rows), so this is
// not the generic sweep.Runner: each tick asks GameHistory once per player that has a queued round, and settles the queued rounds
// it lists, using the report's final bet and win.
const (
	SweepInterval = 5 * time.Minute
	maxAge        = 24 * time.Hour
	scanBatch     = 500
	workers       = 8
	tickExpiry    = 3 * time.Minute

	// QueueName is the name of the queue (wallet:<name>:settle:pending).
	QueueName = "dragongaming"

	historyLayout = "2006-01-02 15:04:05"
)

// The sockets of the sweeper. *walletflow.Flow, *orders.Store and *lock.Locker implement them.
type (
	Settler interface {
		WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
		Settle(ctx context.Context, in walletflow.SettleIn) (*walletflow.Balance, error)
		Direct(ctx context.Context, in walletflow.DirectIn) (*walletflow.Balance, error)
		ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
	}
	RoundOrders interface {
		LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
	}
	TickLock interface {
		TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
	}
)

var _ Settler = (*walletflow.Flow)(nil)

type Sweeper struct {
	cfg  *vendorcfg.Store
	http call.HTTPDoer
	q    *sweep.Queue
	w    Settler
	o    RoundOrders
	tl   TickLock
	now  func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewSweeper(cfg *vendorcfg.Store, h call.HTTPDoer, q *sweep.Queue, w Settler, o RoundOrders, tl TickLock) *Sweeper {
	return &Sweeper{cfg: cfg, http: h, q: q, w: w, o: o, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *Sweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|dragongaming] started, every %v", SweepInterval)
	t := time.NewTicker(SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|dragongaming] stopped")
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
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:"+QueueName+":settle", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	n, err := s.q.Count(ctx)
	if err != nil {
		logx.Errorf("[sweep|dragongaming] reading the queue failed: %v", err)
		return
	}
	if n == 0 {
		return
	}
	s.consumeAndSettle(ctx)
	s.dropStale(ctx)
}

// consumeAndSettle asks GameHistory once per player with queued rounds (the queue itself is the exact set of rounds to check).
func (s *Sweeper) consumeAndSettle(ctx context.Context) {
	pending, err := s.q.Stale(ctx, s.now().UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|dragongaming] scanning the queue failed: %v", err)
		return
	}
	if len(pending) == 0 {
		return
	}
	byPlayer := map[string][]sweep.Pending{}
	for _, pb := range pending {
		byPlayer[pb.PlayerID] = append(byPlayer[pb.PlayerID], pb)
	}
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		settled int
		sem     = make(chan struct{}, workers)
	)
	for player, rounds := range byPlayer {
		wg.Add(1)
		sem <- struct{}{}
		go func(player string, rounds []sweep.Pending) {
			defer wg.Done()
			defer func() { <-sem }()
			n := s.settlePlayer(ctx, player, rounds)
			mu.Lock()
			settled += n
			mu.Unlock()
		}(player, rounds)
	}
	wg.Wait()
	if settled > 0 {
		logx.Infof("[sweep|dragongaming] rounds checked=%d settled=%d", len(pending), settled)
	}
}

// settlePlayer reads one player's GameHistory (from the earliest of their queued rounds to now) and closes the queued rounds it lists.
func (s *Sweeper) settlePlayer(ctx context.Context, player string, rounds []sweep.Pending) int {
	earliest := rounds[0].EnqueuedAtMs
	for _, r := range rounds {
		earliest = min(earliest, r.EnqueuedAtMs)
	}
	history, err := s.gameHistory(ctx, player, time.UnixMilli(earliest), s.now())
	if err != nil {
		logx.Infof("[sweep|dragongaming|u=%s] GameHistory failed, retried next tick: %v", player, err)
		return 0
	}
	byRound := make(map[string]historyRound, len(history))
	for _, h := range history {
		byRound[h.RoundID] = h
	}
	settled := 0
	for _, pb := range rounds {
		hr, ok := byRound[pb.BetNo] // BetNo carries the round id for this vendor
		if !ok {
			continue // still unfinished as far as GameHistory (its most recent 100) shows
		}
		if s.settleRound(ctx, player, pb.BetNo, hr) {
			settled++
		}
	}
	return settled
}

// settleRound closes one round with GameHistory's final figures, like the Credit callback: it settles the open bet of the round if
// there is one, else books the win as a direct credit (a bonus or free-spin round with no Debit). The report's bet_amount is
// authoritative; topping up a difference against the stake that was cached is not done.
func (s *Sweeper) settleRound(ctx context.Context, player, roundID string, hr historyRound) bool {
	did := false
	err := s.w.WithUser(ctx, walletflow.ParseUsername(player), func(ctx context.Context) error {
		// the closing Credit may have landed and dequeued the round while this waited for GameHistory or the lock
		queued, err := s.q.Queued(ctx, player, []string{roundID})
		if err != nil {
			logx.Errorf("[sweep|dragongaming|u=%s|k=%s] idempotency re-check failed: %v", player, roundID, err)
			return nil
		}
		if !queued[roundID] {
			return nil
		}
		orig, _ := s.o.LastByOrderID(ctx, player, roundID)
		gameType, currency := "slots", "USD"
		if orig != nil {
			if orig.GameKey != "" {
				gameType = orig.GameKey
			}
			if orig.Currency != "" {
				currency = orig.Currency
			}
		}
		betAmount, winAmount := centsToYuan(hr.BetAmount), centsToYuan(hr.WinAmount)
		transferNo := roundID + "-sweep"

		var bal *walletflow.Balance
		if orig != nil && orig.Status == orders.StatusOpen && orig.TransType == "bet" {
			bal, err = s.w.Settle(ctx, walletflow.SettleIn{VenCode: Code, Username: player, GameKey: gameType, OrderKey: orig.TransId, Currency: currency, Payout: winAmount})
		} else {
			// the wallet pays out only on a settle, which needs an order: the direct credit opens a zero-stake one first
			bal, err = s.w.Direct(ctx, walletflow.DirectIn{VenCode: Code, Username: player, GameKey: gameType, OrderKey: transferNo, RoundNo: roundID, Currency: currency, Amount: winAmount})
		}
		if err != nil {
			logx.Errorf("[sweep|dragongaming|u=%s|k=%s] settle failed, the round stays queued for the next tick: %v", player, roundID, err)
			return nil
		}
		if cerr := s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: player, GameKey: gameType, OrderKey: transferNo, Valid: betAmount}); cerr != nil {
			logx.Infof("[sweep|dragongaming|u=%s|k=%s] confirm valid failed: %v", player, roundID, cerr)
		}
		if derr := s.q.Dequeue(ctx, player, roundID); derr != nil {
			logx.Errorf("[sweep|dragongaming|u=%s|k=%s] dequeue failed: %v", player, roundID, derr)
			return nil
		}
		did = true
		logx.Infof("[sweep|dragongaming|u=%s|k=%s] settled bet=%.2f win=%.2f balance=%.2f", player, roundID, betAmount, winAmount, bal.Yuan)
		return nil
	})
	if err != nil {
		logx.Infof("[sweep|dragongaming|u=%s|k=%s] could not get the player lock, skipped: %v", player, roundID, err)
		return false
	}
	return did
}

// dropStale gives up on rounds that stayed queued past maxAge: Dragon Gaming never reported them.
func (s *Sweeper) dropStale(ctx context.Context) {
	stale, err := s.q.Stale(ctx, s.now().Add(-maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|dragongaming] scanning for stale rounds failed: %v", err)
		return
	}
	for _, pb := range stale {
		logx.Infof("[sweep|dragongaming|u=%s|k=%s] round waited past the maximum age with no result, dropped: queued %s",
			pb.PlayerID, pb.BetNo, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
		if err := s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo); err != nil {
			logx.Errorf("[sweep|dragongaming|u=%s|k=%s] dropping the round failed: %v", pb.PlayerID, pb.BetNo, err)
		}
	}
}

func centsToYuan(cents int64) float64 { return float64(cents) / 100 }

// historyRound is one settled round of GameHistory(), amounts in cents (the wire format of the callbacks).
type historyRound struct {
	RoundID    string
	BetAmount  int64
	WinAmount  int64
	AmountType string
}

// gameHistory polls the GameHistory() report (doc section 3) for the player's rounds closed between from and to.
func (s *Sweeper) gameHistory(ctx context.Context, player string, from, to time.Time) ([]historyRound, error) {
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.ApiKey == "" || cfg.BaseAPIURL == "" {
		return nil, errors.New("dragongaming: not configured")
	}
	body, err := json.Marshal(map[string]any{
		"api_key": cfg.ApiKey, "player_id": player, "amount_type": "real",
		"start_date": from.UTC().Format(historyLayout), "end_date": to.UTC().Format(historyLayout), "page_num": 1,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal game-history request: %w", err)
	}
	url := strings.TrimRight(cfg.BaseAPIURL, "/") + "/games/game-history/"
	status, raw, err := call.PostJSON(ctx, s.http, url, body, nil)
	if err != nil {
		return nil, fmt.Errorf("game-history request failed: %w", err)
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("game-history request failed: http status %d", status)
	}
	// the live response nests the payload under "result"; the doc's example shows game_history at the top level, but production does
	// not (confirmed against the live endpoint)
	var rsp struct {
		Result struct {
			GameHistory struct {
				Headers []string `json:"headers"`
				Data    [][]any  `json:"data"`
			} `json:"game_history"`
		} `json:"result"`
		Error       int `json:"error"`
		ErrorDetail struct {
			ID      int    `json:"id"`
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error_detail"`
	}
	if err := json.Unmarshal(raw, &rsp); err != nil {
		return nil, fmt.Errorf("parse game-history response: %w body=%s", err, raw)
	}
	if rsp.Error != 0 {
		return nil, fmt.Errorf("game-history api error id=%d code=%s message=%s", rsp.ErrorDetail.ID, rsp.ErrorDetail.Code, rsp.ErrorDetail.Message)
	}
	// the headers are documented as: game_name, round_id, bet_amount, win_amount, amount_type, timestamp
	rounds := make([]historyRound, 0, len(rsp.Result.GameHistory.Data))
	for _, row := range rsp.Result.GameHistory.Data {
		if len(row) < 5 {
			continue
		}
		rounds = append(rounds, historyRound{RoundID: toStr(row[1]), BetAmount: toInt64(row[2]), WinAmount: toInt64(row[3]), AmountType: toStr(row[4])})
	}
	return rounds, nil
}

func toStr(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatInt(int64(t), 10)
	default:
		return fmt.Sprintf("%v", t)
	}
}

func toInt64(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	default:
		return 0
	}
}
