package luckoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// LuckoAI's settlements come from one place, GET /api/game/transaction/latest, which only the Fetcher calls. It stores each settled
// bet locally (by its bet id); two consumers read that store, as in the legacy gateway:
//
//   - the settle sweeper (a sweep.Runner over SettleSource) settles the bets the bet callback queued as open
//     (wallet:luckoai:settle:pending) once the vendor shows them settled, in case the payout callback never came;
//   - the VBSweeper confirms the valid bet that LuckoAI reports (valid_bet_turnover) for the bets queued for it
//     (wallet:luckoai:vb_pending): every bet a payout or the settle sweeper settled.
const (
	FetchInterval = 5 * time.Second
	SettleTick    = 30 * time.Second
	VBTick        = 5 * time.Second
	maxAge        = 24 * time.Hour
	scanBatch     = 500
	tickExpiry    = 3 * time.Minute
	overlapSec    = int64(2)
	zeroVBWait    = 60 * time.Second // a valid bet of 0 is believed only this long after the bet was queued

	// scale is the cents the stored bet data is kept in (the legacy LuckoaiScale).
	scale = 100

	// Currency is the fallback when the player's wallet currency is unknown.
	Currency = "USDT"

	// Legacy Redis keys. The settle sweeper's queue has a cursor key of its own: the real cursor (wallet:luckoai:settle:cursor) is the
	// Fetcher's, so the runner must not write it.
	SettlePendingKey    = "wallet:luckoai:settle:pending"
	SettleRunnerKey     = "wallet:luckoai:settle:runner_cursor"
	ValidPendingKey     = "wallet:luckoai:vb_pending"
	ValidCursorKey      = "wallet:luckoai:vb_cursor"
	storedBetPrefix     = "wallet:luckoai:betdata:"
	storedBetTTLSeconds = 48 * 60 * 60

	statusWon    = 1
	statusLost   = 2
	statusRefund = 3

	// The vendor's own bet statuses.
	apiSettled       = 1
	apiCancelled     = 2 // by the user
	apiInvalid       = 3
	apiSettleInvalid = 4 // the settlement was made invalid
)

// Queues are the queues of LuckoAI: Settle is the runner's view of the open bets, Fetch the same bets with the real cursor, Valid the
// valid-bet queue.
type Queues struct{ Settle, Fetch, Valid *sweep.Queue }

func NewQueues(rds *redis.Redis) Queues {
	return Queues{
		Settle: sweep.NewQueueKeys(rds, SettlePendingKey, SettleRunnerKey),
		Fetch:  sweep.NewQueue(rds, "luckoai"), // wallet:luckoai:settle:pending and wallet:luckoai:settle:cursor
		Valid:  sweep.NewQueueKeys(rds, ValidPendingKey, ValidCursorKey),
	}
}

// StoredBet is one bet of the vendor's history the Fetcher stored.
type StoredBet struct {
	PlayerID       string `json:"player_id"`
	RoundNo        string `json:"round_no"`
	BetAmount      int64  `json:"bet_amount"`       // cents
	WinAmount      int64  `json:"win_amount"`       // cents, the gross payout
	ValidBetAmount int64  `json:"valid_bet_amount"` // cents, valid_bet_turnover capped at the bet
	Status         int    `json:"status"`
	GameCode       string `json:"game_code"` // game_id-inst_id: the game key of the callbacks
}

// Store keeps the bet data the Fetcher writes and the consumers read.
type Store struct{ rds *redis.Redis }

func NewStore(rds *redis.Redis) *Store { return &Store{rds: rds} }

func (s *Store) Put(ctx context.Context, betNo string, b StoredBet) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return s.rds.SetexCtx(ctx, storedBetPrefix+betNo, string(raw), storedBetTTLSeconds)
}

// Get returns the stored bet; ok is false when the Fetcher has not written it yet.
func (s *Store) Get(ctx context.Context, betNo string) (*StoredBet, bool, error) {
	v, err := s.rds.GetCtx(ctx, storedBetPrefix+betNo)
	if errors.Is(err, redis.Nil) || (err == nil && v == "") {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var b StoredBet
	if err := json.Unmarshal([]byte(v), &b); err != nil {
		return nil, false, err
	}
	return &b, true, nil
}

// TickLock is the cluster lock of a tick. *lock.Locker implements it.
type TickLock interface {
	TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
}

// BetOrders finds and records the orders the callbacks left. *orders.Store implements it.
type BetOrders interface {
	ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
	IntID(ctx context.Context, username, orderKey string) int64
	Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
}

// account is the player's name in the order list: "user<id>" whatever form the vendor's user id has.
func account(player string) string {
	return "user" + strconv.FormatInt(walletflow.ParseUsername(player), 10)
}

// ---- settle sweeper: a sweep.Source over the stored bets ------------------------------------------

type SettleSource struct {
	store  *Store
	q      *sweep.Queue
	vq     *sweep.Queue
	orders BetOrders
	newID  func() string
	now    func() time.Time
}

func NewSettleSource(st *Store, q Queues, o BetOrders, newID func() string) *SettleSource {
	return &SettleSource{store: st, q: q.Settle, vq: q.Valid, orders: o, newID: newID, now: time.Now}
}

func (s *SettleSource) Name() string    { return "luckoai" }
func (s *SettleSource) VenCode() string { return Code }

// Fetch returns the queued bets the Fetcher has stored, grouped by player and round. The cursor means nothing here: the stored bets
// are the feed.
func (s *SettleSource) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	pending, err := s.q.Stale(ctx, math.MaxInt64, scanBatch)
	if err != nil {
		return nil, cursor, err
	}
	byKey := map[string]int{}
	var rounds []sweep.Round
	for _, pb := range pending {
		stored, ok, err := s.store.Get(ctx, pb.BetNo)
		if err != nil {
			logx.WithContext(ctx).Infof("[sweep|luckoai|u=%s|k=%s] reading the stored bet failed bet_no=%s: %v", pb.PlayerID, pb.BetNo, pb.BetNo, err)
			continue
		}
		if !ok {
			continue // the Fetcher has not written this bet yet: next tick
		}
		bet := float64(stored.BetAmount) / scale
		var credit float64
		outcome := sweep.Lost
		switch stored.Status {
		case statusWon:
			credit, outcome = float64(stored.WinAmount)/scale, sweep.Won
		case statusRefund:
			credit, outcome = bet, sweep.Refund
		}
		item := sweep.Item{BetNo: pb.BetNo, Outcome: outcome, Bet: bet, Credit: credit, After: s.after(stored, credit, outcome)}
		key := stored.PlayerID + "|" + stored.RoundNo
		if i, ok := byKey[key]; ok {
			rounds[i].Items = append(rounds[i].Items, item)
			continue
		}
		byKey[key] = len(rounds)
		rounds = append(rounds, sweep.Round{PlayerID: stored.PlayerID, RoundNo: stored.RoundNo, GameKey: stored.GameCode, Items: []sweep.Item{item}})
	}
	return rounds, cursor, nil
}

// after is what the legacy sweeper did once a bet was settled: queue it for its valid bet (a retried queue rather than an inline
// call), and record the payout under the bet's id.
func (s *SettleSource) after(stored *StoredBet, credit float64, outcome sweep.Outcome) func(context.Context, sweep.Item, *walletflow.Balance) {
	return func(ctx context.Context, it sweep.Item, bal *walletflow.Balance) {
		if err := s.vq.Enqueue(ctx, stored.PlayerID, it.BetNo); err != nil {
			logx.WithContext(ctx).Infof("[sweep|luckoai|u=%s|k=%s] queueing the valid bet failed (ignored): bet_no=%s: %v", stored.PlayerID, it.BetNo, it.BetNo, err)
		}
		status := 2
		switch outcome {
		case sweep.Won:
			status = 3
		case sweep.Lost:
			status = 4
		}
		user := account(stored.PlayerID)
		var prior int64
		if bet, _ := s.orders.ByTransID(ctx, user, it.BetNo); bet != nil {
			prior = bet.BalanceNew // the balance after the bet is the balance before the payout
		}
		s.orders.Save(ctx, &orders.Info{
			TransId: it.BetNo, OrderID: stored.RoundNo, RoundID: stored.RoundNo, UserID: user, Amount: money.ToMinor(credit), Currency: Currency,
			TransType: "payout", GameKey: stored.GameCode, Balance: prior, BalanceNew: bal.Minor, CreateTime: s.now(), Status: status,
			IntTransId: s.newID(), WalletLogId: strconv.FormatInt(bal.OrderID, 10),
		}, nil, nil, "")
	}
}

// ---- Fetcher --------------------------------------------------------------------------------------

type transaction struct {
	ID               string `json:"id"` // the bet id of the callbacks
	UserID           string `json:"user_id"`
	GameID           string `json:"game_id"`
	InstID           string `json:"inst_id"`
	RoundID          int64  `json:"round_id"`
	BetAmount        string `json:"bet_amount"`
	ValidBetTurnover string `json:"valid_bet_turnover"` // removes hedge and tie amounts
	WinAmount        string `json:"win_amount"`         // the gross payout
	Status           int    `json:"status"`             // 0 placed, 1 settled, 2 cancelled, 3 invalid, 4 settlement invalidated
	UpdateTime       int64  `json:"update_time"`        // ms: the cursor
}

type latestResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Transactions []transaction `json:"transactions"`
	} `json:"data"`
}

type fetched struct {
	player, round, betNo string
	StoredBet
}

// Fetcher polls the transaction history and stores the settled bets. It is the only component that calls the vendor.
type Fetcher struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	store  *Store
	q      Queues
	orders BetOrders
	tl     TickLock
	now    func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewFetcher(cfg *vendorcfg.Store, h call.HTTPDoer, st *Store, q Queues, o BetOrders, tl TickLock) *Fetcher {
	return &Fetcher{cfg: cfg, http: h, store: st, q: q, orders: o, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (f *Fetcher) Start() {
	defer close(f.done)
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|luckoai] bet data fetcher started, every %v", FetchInterval)
	t := time.NewTicker(FetchInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|luckoai] bet data fetcher stopped")
			return
		case <-t.C:
			f.Tick(ctx)
		}
	}
}

// Stop ends the loop and waits for a running tick to finish.
func (f *Fetcher) Stop() {
	if f.cancel != nil {
		f.cancel()
		<-f.done
	}
}

// Tick runs one fetch (exported for tests). Only one instance of the cluster gets the tick lock (the legacy lock name).
func (f *Fetcher) Tick(ctx context.Context) {
	unlock, ok := f.tl.TryLock(ctx, "rs:gc:sweep:luckoai:fetch", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	f.fetch(ctx)
}

func (f *Fetcher) fetch(ctx context.Context) {
	cfg, err := vendorcfg.Load[Config](ctx, f.cfg, Code)
	if err != nil {
		logx.Errorf("[sweep|luckoai] settings unavailable: %v", err)
		return
	}
	cursor, err := f.q.Fetch.Cursor(ctx)
	if err != nil {
		logx.Errorf("[sweep|luckoai] reading the cursor failed: %v", err)
		return
	}
	if cursor == 0 {
		cursor = f.bootstrap(ctx)
	}
	rounds, newCursor, err := f.settled(ctx, cfg, cursor)
	if err != nil {
		logx.Errorf("[sweep|luckoai] fetching the settled bets failed, the cursor stays: %v", err)
		return
	}
	stored := 0
	for _, r := range rounds {
		if err := f.store.Put(ctx, r.betNo, r.StoredBet); err != nil {
			logx.Infof("[sweep|luckoai|u=%s|k=%s] storing the bet failed bet_no=%s: %v", r.player, r.betNo, r.betNo, err)
			continue
		}
		stored++
		// self-heal: this settled bet is queued for its valid bet whether or not the payout callback's own enqueue worked (the queue keeps
		// a member's first enqueue time). Only if the order id resolves, so a bet the sweeper could never confirm is not queued.
		if f.orders.IntID(ctx, account(r.player), r.betNo) > 0 {
			if err := f.q.Valid.Enqueue(ctx, r.player, r.betNo); err != nil {
				logx.Infof("[sweep|luckoai|u=%s|k=%s] self-heal queueing of the valid bet failed bet_no=%s: %v", r.player, r.betNo, r.betNo, err)
			}
		}
	}
	save := max(newCursor-overlapSec, cursor)
	if err := f.q.Fetch.SetCursor(ctx, save); err != nil {
		logx.Errorf("[sweep|luckoai] saving the cursor failed: %v", err)
	}
	if stored > 0 {
		logx.Infof("[sweep|luckoai] bet data stored: bets=%d cursor=%d->%d", stored, cursor, save)
	}
}

// bootstrap picks a cursor when none was saved: just before the oldest queued bet, never more than a day back; with nothing queued,
// now.
func (f *Fetcher) bootstrap(ctx context.Context) int64 {
	now := f.now().Unix()
	ms, ok, err := f.q.Fetch.EarliestMs(ctx)
	if err != nil || !ok {
		logx.Infof("[sweep|luckoai] no cursor and nothing queued, starting from now: %d", now)
		return now
	}
	return max(ms/1000-overlapSec, now-int64(maxAge/time.Second))
}

// settled asks the vendor for what changed since the cursor and returns the settled bets with the cursor to continue from. With
// nothing changed the cursor moves to a minute ago, so the same empty window is not asked again (the vendor's spec).
func (f *Fetcher) settled(ctx context.Context, cfg Config, fromSec int64) ([]fetched, int64, error) {
	params := map[string]string{"agent_id": cfg.MerchantCode, "last_time": strconv.FormatInt(fromSec*1000, 10), "timestamp": strconv.FormatInt(f.now().UnixMilli(), 10)}
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	q.Set("sign", BuildSign(params, cfg.SecretKey))
	_, raw, err := call.Do(ctx, f.http, "GET", strings.TrimRight(cfg.BaseAPIURL, "/")+"/api/game/transaction/latest?"+q.Encode(), nil, map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return nil, fromSec, fmt.Errorf("request failed: %v", err)
	}
	var resp latestResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fromSec, fmt.Errorf("parse the response: %v", err)
	}
	if resp.Code != CodeSuccess {
		return nil, fromSec, fmt.Errorf("vendor code %d: %s", resp.Code, resp.Message)
	}
	if len(resp.Data.Transactions) == 0 {
		return nil, f.now().Unix() - 60, nil
	}

	var out []fetched
	var latest int64
	for _, tx := range resp.Data.Transactions {
		if sec := tx.UpdateTime / 1000; sec > latest {
			latest = sec
		}
		var status int
		switch tx.Status {
		case apiSettled:
			if win, _ := strconv.ParseFloat(tx.WinAmount, 64); win > 0 {
				status = statusWon
			} else {
				status = statusLost
			}
		case apiCancelled, apiInvalid, apiSettleInvalid:
			status = statusRefund
		default:
			continue // placed or unknown: not settled
		}
		bet, _ := strconv.ParseFloat(tx.BetAmount, 64)
		win, _ := strconv.ParseFloat(tx.WinAmount, 64)
		valid, _ := strconv.ParseFloat(tx.ValidBetTurnover, 64)
		betCents := int64(bet * scale)
		round := strconv.FormatInt(tx.RoundID, 10)
		out = append(out, fetched{player: tx.UserID, round: round, betNo: tx.ID, StoredBet: StoredBet{
			PlayerID: tx.UserID, RoundNo: round, BetAmount: betCents, WinAmount: int64(win * scale), ValidBetAmount: min(int64(valid*scale), betCents),
			Status: status, GameCode: tx.GameID + "-" + tx.InstID,
		}})
	}
	return out, latest, nil
}

// ---- valid bet sweeper ----------------------------------------------------------------------------

// The sockets of the VBSweeper. *walletflow.Flow implements Settler.
type Settler interface {
	WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
	ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
}

var _ Settler = (*walletflow.Flow)(nil)

// VBSweeper confirms the valid bet LuckoAI reports for the queued bets, once the Fetcher has stored it.
type VBSweeper struct {
	store  *Store
	q      *sweep.Queue
	w      Settler
	orders BetOrders
	tl     TickLock
	now    func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewVBSweeper(st *Store, q Queues, w Settler, o BetOrders, tl TickLock) *VBSweeper {
	return &VBSweeper{store: st, q: q.Valid, w: w, orders: o, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *VBSweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|luckoai] valid bet sweeper started, every %v", VBTick)
	t := time.NewTicker(VBTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|luckoai] valid bet sweeper stopped")
			return
		case <-t.C:
			s.Tick(ctx)
		}
	}
}

// Stop ends the loop and waits for a running tick to finish.
func (s *VBSweeper) Stop() {
	if s.cancel != nil {
		s.cancel()
		<-s.done
	}
}

// Tick runs one sweep (exported for tests). Only one instance of the cluster gets the tick lock (the legacy lock name).
func (s *VBSweeper) Tick(ctx context.Context) {
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:luckoai:vb", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	n, _ := s.q.Count(ctx)
	if n > 0 {
		s.enrich(ctx)
		s.dropStale(ctx)
	}
}

func (s *VBSweeper) enrich(ctx context.Context) {
	bets, err := s.q.Stale(ctx, math.MaxInt64, scanBatch)
	if err != nil {
		logx.Errorf("[sweep|luckoai] scanning the valid-bet queue failed: %v", err)
		return
	}
	for _, bet := range bets {
		stored, ok, err := s.store.Get(ctx, bet.BetNo)
		if err != nil {
			logx.Infof("[sweep|luckoai|u=%s|k=%s] reading the stored bet failed bet_no=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, err)
			continue
		}
		if !ok {
			continue // the Fetcher has not written this window yet: next tick
		}
		// valid_bet_turnover is filled in by the vendor asynchronously: the first fetch may say 0. Wait up to a minute for the Fetcher to
		// overwrite the stored bet; after that 0 is final (a tie, or the vendor never fills it) and is confirmed as 0.
		if stored.ValidBetAmount == 0 {
			age := s.now().UnixMilli() - bet.EnqueuedAtMs
			if age < zeroVBWait.Milliseconds() {
				continue
			}
			logx.Infof("[sweep|luckoai|u=%s|k=%s] valid bet still 0 after the wait, confirmed as 0: bet_no=%s age=%dms", bet.PlayerID, bet.BetNo, bet.BetNo, age)
		}
		user := account(bet.PlayerID)
		orderID := s.orders.IntID(ctx, user, bet.BetNo)
		var cvErr error
		lockErr := s.w.WithUser(ctx, walletflow.ParseUsername(bet.PlayerID), func(ctx context.Context) error {
			cvErr = s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: user, GameKey: stored.GameCode, OrderKey: bet.BetNo, OrderID: orderID, Valid: float64(stored.ValidBetAmount) / scale})
			return nil
		})
		if lockErr != nil {
			logx.Infof("[sweep|luckoai|u=%s|k=%s] could not get the player lock, skipped: %v", bet.PlayerID, bet.BetNo, lockErr)
			continue
		}
		if cvErr != nil {
			logx.Errorf("[sweep|luckoai|u=%s|k=%s] confirming the valid bet failed, retried next tick: bet_no=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, cvErr)
			continue
		}
		if err := s.q.Dequeue(ctx, bet.PlayerID, bet.BetNo); err != nil {
			logx.Errorf("[sweep|luckoai|u=%s|k=%s] dequeue failed: %v", bet.PlayerID, bet.BetNo, err)
		}
		logx.Infof("[sweep|luckoai|u=%s|k=%s] valid bet confirmed: round=%s bet_no=%s valid_bet=%.2f", bet.PlayerID, bet.BetNo, stored.RoundNo, bet.BetNo, float64(stored.ValidBetAmount)/scale)
	}
}

// dropStale gives up on bets whose valid bet never came within 24 hours.
func (s *VBSweeper) dropStale(ctx context.Context) {
	stale, err := s.q.Stale(ctx, s.now().Add(-maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|luckoai] scanning for stale valid-bet entries failed: %v", err)
		return
	}
	for _, pb := range stale {
		logx.Errorf("[sweep|luckoai|u=%s|k=%s] valid bet confirmation waited past the maximum age (%v), dropped: bet_no=%s queued %s", pb.PlayerID, pb.BetNo, maxAge, pb.BetNo, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
		if err := s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo); err != nil {
			logx.Errorf("[sweep|luckoai|u=%s|k=%s] dropping the entry failed: %v", pb.PlayerID, pb.BetNo, err)
		}
	}
}
