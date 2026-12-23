package cfa88

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// CFA88's tickets come from one place, GET /api/v1/tickets, which only the Fetcher calls. It stores each settled ticket locally (by its
// sid, the bet); two consumers read that store, as in the legacy gateway:
//
//   - the settle sweeper (a sweep.Runner over SettleSource) settles the tickets the bet callback queued as open
//     (wallet:cfa88:settle:pending) once the report shows them settled, in case the settle callback never came;
//   - the VBSweeper confirms the valid bet of the tickets queued for it (wallet:cfa88:vb_pending): the settled tickets of games whose
//     stake does not count as the valid bet by itself.
const (
	FetchInterval = 30 * time.Second
	SettleTick    = 5 * time.Second
	VBTick        = 5 * time.Second
	maxAge        = 24 * time.Hour
	scanBatch     = 500
	tickExpiry    = 3 * time.Minute
	overlapSec    = int64(2)
	maxPages      = 50 // a safety cap: with the page size below it is well above a tick's worth of tickets

	// scale is the cents the stored bet data is kept in (the legacy Cfa88Scale).
	scale = 100

	// Legacy Redis keys. The settle sweeper's queue has a cursor key of its own: the real cursor (wallet:cfa88:settle:cursor) is the
	// Fetcher's, so the runner must not write it.
	SettlePendingKey    = "wallet:cfa88:settle:pending"
	SettleRunnerKey     = "wallet:cfa88:settle:runner_cursor"
	ValidPendingKey     = "wallet:cfa88:vb_pending"
	ValidCursorKey      = "wallet:cfa88:vb_cursor"
	storedBetPrefix     = "wallet:cfa88:betdata:"
	storedBetTTLSeconds = 48 * 60 * 60

	statusWon    = 1
	statusLost   = 2
	statusRefund = 3
)

// Queues are the queues of CFA88: Settle is the runner's view of the open tickets, Fetch the same tickets with the real cursor, Valid
// the valid-bet queue.
type Queues struct{ Settle, Fetch, Valid *sweep.Queue }

func NewQueues(rds *redis.Redis) Queues {
	return Queues{
		Settle: sweep.NewQueueKeys(rds, SettlePendingKey, SettleRunnerKey),
		Fetch:  sweep.NewQueue(rds, "cfa88"), // wallet:cfa88:settle:pending and wallet:cfa88:settle:cursor
		Valid:  sweep.NewQueueKeys(rds, ValidPendingKey, ValidCursorKey),
	}
}

// StoredBet is one ticket the Fetcher stored.
type StoredBet struct {
	PlayerID       string `json:"player_id"`
	RoundNo        string `json:"round_no"`
	BetAmount      int64  `json:"bet_amount"`       // cents
	WinAmount      int64  `json:"win_amount"`       // cents
	ValidBetAmount int64  `json:"valid_bet_amount"` // cents; 0 for a tie or refund
	Status         int    `json:"status"`
}

// Store keeps the ticket data the Fetcher writes and the consumers read.
type Store struct{ rds *redis.Redis }

func NewStore(rds *redis.Redis) *Store { return &Store{rds: rds} }

func (s *Store) Put(ctx context.Context, betNo string, b StoredBet) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return s.rds.SetexCtx(ctx, storedBetPrefix+betNo, string(raw), storedBetTTLSeconds)
}

// Get returns the stored ticket; ok is false when the Fetcher has not written it yet.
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

// IntIDs resolves the wallet order id of a bet (0 when unknown). *orders.Store implements it.
type IntIDs interface {
	IntID(ctx context.Context, username, orderKey string) int64
}

// RoundOrders finds the cached order of a ticket by its order id (the sid) and rewrites its status. *orders.Store implements it.
type RoundOrders interface {
	LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
	UpdateStatus(ctx context.Context, userID, transID string, status int, balanceNew int64) error
}

// ---- settle sweeper: a sweep.Source over the stored tickets ---------------------------------------

type SettleSource struct {
	store  *Store
	q      *sweep.Queue
	orders RoundOrders
}

func NewSettleSource(st *Store, q Queues, o RoundOrders) *SettleSource {
	return &SettleSource{store: st, q: q.Settle, orders: o}
}

func (s *SettleSource) Name() string    { return "cfa88" }
func (s *SettleSource) VenCode() string { return Code }

// Fetch returns the queued tickets the Fetcher has stored, grouped by player and round. The cursor means nothing here: the stored
// tickets are the feed.
func (s *SettleSource) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	pending, err := s.q.Stale(ctx, math.MaxInt64, scanBatch)
	if err != nil {
		return nil, cursor, err
	}
	logx.WithContext(ctx).Infof("[sweep|cfa88] open ticket queue size: %d", len(pending))
	byKey := map[string]int{}
	var rounds []sweep.Round
	for _, pb := range pending {
		stored, ok, err := s.store.Get(ctx, pb.BetNo)
		if err != nil {
			logx.WithContext(ctx).Infof("[sweep|cfa88|u=%s|k=%s] reading the stored ticket failed bet_no=%s: %v", pb.PlayerID, pb.BetNo, pb.BetNo, err)
			continue
		}
		if !ok {
			continue // the Fetcher has not written this ticket yet: next tick
		}
		// the player of the queue entry is the one queue operations use
		if stored.PlayerID != pb.PlayerID {
			logx.WithContext(ctx).Infof("[sweep|cfa88|u=%s|k=%s] player ids differ: queue=%s stored=%s bet_no=%s, the queue's is used", pb.PlayerID, pb.BetNo, pb.PlayerID, stored.PlayerID, pb.BetNo)
		}
		player := pb.PlayerID
		bet := float64(stored.BetAmount) / scale
		var credit float64
		outcome := sweep.Lost
		switch stored.Status {
		case statusWon:
			credit, outcome = float64(stored.WinAmount)/scale, sweep.Won
		case statusRefund:
			credit, outcome = bet, sweep.Refund
		}
		valid := bet
		item := sweep.Item{BetNo: pb.BetNo, Outcome: outcome, Bet: bet, Credit: credit, Valid: &valid, After: s.after(player, pb.BetNo, outcome)}
		key := player + "|" + stored.RoundNo
		if i, ok := byKey[key]; ok {
			rounds[i].Items = append(rounds[i].Items, item)
			continue
		}
		byKey[key] = len(rounds)
		rounds = append(rounds, sweep.Round{PlayerID: player, RoundNo: stored.RoundNo, GameKey: GameKey, Items: []sweep.Item{item}})
	}
	return rounds, cursor, nil
}

// after gives the cached order of the ticket (found by its order id, the sid) the status the legacy sweeper gave it.
func (s *SettleSource) after(player, sid string, outcome sweep.Outcome) func(context.Context, sweep.Item, *walletflow.Balance) {
	return func(ctx context.Context, _ sweep.Item, bal *walletflow.Balance) {
		o, err := s.orders.LastByOrderID(ctx, player, sid)
		if err != nil || o == nil {
			return
		}
		status := 2
		switch outcome {
		case sweep.Won:
			status = 3
		case sweep.Lost:
			status = 4
		}
		if err := s.orders.UpdateStatus(ctx, player, o.TransId, status, bal.Minor); err != nil {
			logx.WithContext(ctx).Infof("[sweep|cfa88|u=%s|k=%s] updating the cached order failed (ignored): %v", player, sid, err)
		}
	}
}

// ---- Fetcher --------------------------------------------------------------------------------------

type ticketJSON struct {
	Sid              string `json:"sid"`
	BetAmount        string `json:"bet_amount"`
	ValidStake       string `json:"valid_stake"`
	TicketAmount     string `json:"ticket_amount"`
	Result           string `json:"result"`
	WinLossAmount    string `json:"win_loss_amount"`
	MemberRefID      string `json:"member_ref_id"`
	ModifiedDateTime string `json:"modified_date_time"`
	SettledDateTime  string `json:"settled_date_time"`
}

type ticketsPage struct {
	TotalPage int          `json:"totalPage"`
	Data      []ticketJSON `json:"data"`
}

type fetched struct {
	player, round, betNo string
	bet, win, valid      int64
	status               int
}

// Fetcher polls the tickets API and stores the settled tickets. It is the only component that calls the vendor.
type Fetcher struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	store  *Store
	q      Queues
	orders IntIDs
	tl     TickLock
	now    func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewFetcher(cfg *vendorcfg.Store, h call.HTTPDoer, st *Store, q Queues, o IntIDs, tl TickLock) *Fetcher {
	return &Fetcher{cfg: cfg, http: h, store: st, q: q, orders: o, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (f *Fetcher) Start() {
	defer close(f.done)
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|cfa88] ticket fetcher started, every %v", FetchInterval)
	t := time.NewTicker(FetchInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|cfa88] ticket fetcher stopped")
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
	unlock, ok := f.tl.TryLock(ctx, "rs:gc:sweep:cfa88:fetch", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	f.fetch(ctx)
}

func (f *Fetcher) fetch(ctx context.Context) {
	cursor, err := f.q.Fetch.Cursor(ctx)
	if err != nil {
		logx.Errorf("[sweep|cfa88] reading the cursor failed: %v", err)
		return
	}
	if cursor == 0 {
		cursor = f.bootstrap(ctx)
	}
	rounds, newCursor, err := f.settled(ctx, cursor)
	if err != nil {
		logx.Errorf("[sweep|cfa88] fetching the settled tickets failed, the cursor stays: %v", err)
		return
	}
	stored := 0
	for _, r := range rounds {
		if err := f.store.Put(ctx, r.betNo, StoredBet{PlayerID: r.player, RoundNo: r.round, BetAmount: r.bet, WinAmount: r.win, ValidBetAmount: r.valid, Status: r.status}); err != nil {
			logx.Infof("[sweep|cfa88|u=%s|k=%s] storing the ticket failed bet_no=%s: %v", r.player, r.betNo, r.betNo, err)
			continue
		}
		stored++
		// self-heal: this settled ticket is queued for its valid bet whether or not the callback's own enqueue worked (the queue keeps a
		// member's first enqueue time). Only if the order id resolves, so a ticket the sweeper could never confirm is not queued.
		if f.orders.IntID(ctx, r.player, r.betNo) > 0 {
			if err := f.q.Valid.Enqueue(ctx, r.player, r.betNo); err != nil {
				logx.Infof("[sweep|cfa88|u=%s|k=%s] self-heal queueing of the valid bet failed bet_no=%s: %v", r.player, r.betNo, r.betNo, err)
			}
		}
	}
	save := max(newCursor-overlapSec, cursor)
	if err := f.q.Fetch.SetCursor(ctx, save); err != nil {
		logx.Errorf("[sweep|cfa88] saving the cursor failed: %v", err)
	}
	logx.Infof("[sweep|cfa88] ticket data stored: rounds=%d tickets=%d cursor=%d->%d", len(rounds), stored, cursor, save)
}

// bootstrap picks a cursor when none was saved: just before the oldest queued ticket, never more than a day back; with nothing queued,
// now.
func (f *Fetcher) bootstrap(ctx context.Context) int64 {
	now := f.now().Unix()
	ms, ok, err := f.q.Fetch.EarliestMs(ctx)
	if err != nil || !ok {
		return now
	}
	return max(ms/1000-overlapSec, now-int64(maxAge/time.Second))
}

// settled asks GET /api/v1/tickets for the tickets modified since the cursor and returns the settled ones, one per ticket (the sid is
// the round, the bet and the order), with the cursor to continue from (the latest modified time seen).
func (f *Fetcher) settled(ctx context.Context, from int64) ([]fetched, int64, error) {
	cfg, err := vendorcfg.Load[Config](ctx, f.cfg, Code)
	if err != nil {
		return nil, from, err
	}
	byKey := map[string]int{}
	var out []fetched
	latest := from
	any := false
	for page := 1; page <= maxPages; page++ {
		params := url.Values{}
		params.Set("from_modified_date_time", time.Unix(from, 0).UTC().Format(time.RFC3339))
		params.Set("to_modified_date_time", f.now().UTC().Format(time.RFC3339)) // required by the API: 400 if absent
		params.Set("account_id", cfg.PartnerAccountId)
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", "100")
		status, raw, err := call.Do(ctx, f.http, "GET", cfg.ApiURL+"/api/v1/tickets?"+params.Encode(), nil, map[string]string{
			"X-Api-Token": cfg.ApiToken,
			"X-Count":     "TC001", // opts into the paginated response shape
		})
		if err != nil {
			return nil, from, err
		}
		if status < 200 || status > 299 {
			return nil, from, fmt.Errorf("tickets: http status %d", status)
		}
		var resp ticketsPage
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, from, fmt.Errorf("parsing the tickets response failed: %v", err)
		}
		for _, t := range resp.Data {
			if t.SettledDateTime == "" {
				continue // not settled yet: a later tick
			}
			any = true
			bet := parseCents(t.BetAmount)
			valid := parseCents(t.ValidStake)
			if valid == 0 {
				valid = parseCents(t.TicketAmount) // when valid_stake is absent
			}
			var status int
			var win int64
			switch t.Result {
			case "win":
				// ponytail: the gross credit is the bet plus the member's profit and loss, so the player's net equals the vendor's
				// win_loss_amount whatever the ante. Check against a real missed settlement before trusting cents parity.
				status = statusWon
				win = bet + parseCents(t.WinLossAmount)
			case "loss":
				status = statusLost
			default: // draw, refund, cancel, void
				status = statusRefund
			}
			r := fetched{player: t.MemberRefID, round: t.Sid, betNo: t.Sid, bet: bet, win: win, valid: valid, status: status}
			// a ticket twice in the window: the later one wins (the legacy code kept a map)
			key := t.MemberRefID + "|" + t.Sid
			if i, dup := byKey[key]; dup {
				out[i] = r
			} else {
				byKey[key] = len(out)
				out = append(out, r)
			}
			if sec := parseISOSeconds(t.ModifiedDateTime); sec > latest {
				latest = sec
			}
		}
		if page >= resp.TotalPage || len(resp.Data) == 0 {
			break
		}
	}
	if !any {
		// nothing settled in this window: move past it, so it is not scanned for ever
		return nil, f.now().Unix() - 60, nil
	}
	return out, latest, nil
}

// parseCents converts a decimal string (yuan, USDT) to cents.
func parseCents(s string) int64 {
	f, _ := strconv.ParseFloat(s, 64)
	return int64(math.Round(f * scale))
}

// parseISOSeconds parses an ISO 8601 timestamp to unix seconds; 0 on failure.
func parseISOSeconds(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// ---- valid bet sweeper ----------------------------------------------------------------------------

// The sockets of the VBSweeper. *walletflow.Flow implements Settler.
type Settler interface {
	WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
	ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
}

var _ Settler = (*walletflow.Flow)(nil)

// VBSweeper confirms the valid bet of the queued tickets from their stored data.
type VBSweeper struct {
	store *Store
	q     *sweep.Queue
	w     Settler
	tl    TickLock
	now   func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewVBSweeper(st *Store, q Queues, w Settler, tl TickLock) *VBSweeper {
	return &VBSweeper{store: st, q: q.Valid, w: w, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *VBSweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|cfa88] valid bet sweeper started, every %v", VBTick)
	t := time.NewTicker(VBTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|cfa88] valid bet sweeper stopped")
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
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:cfa88:vb", tickExpiry)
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
		logx.Errorf("[sweep|cfa88] scanning the valid-bet queue failed: %v", err)
		return
	}
	for _, bet := range bets {
		stored, ok, err := s.store.Get(ctx, bet.BetNo)
		if err != nil {
			logx.Infof("[sweep|cfa88|u=%s|k=%s] reading the stored ticket failed bet_no=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, err)
			continue
		}
		if !ok {
			continue // the Fetcher has not written this window yet: next tick
		}
		if stored.ValidBetAmount == 0 {
			// a tie or refund: the valid bet stays 0, the entry just leaves the queue
			if err := s.q.Dequeue(ctx, bet.PlayerID, bet.BetNo); err != nil {
				logx.Errorf("[sweep|cfa88|u=%s|k=%s] dequeue failed: %v", bet.PlayerID, bet.BetNo, err)
			}
			continue
		}
		var cvErr error
		lockErr := s.w.WithUser(ctx, walletflow.ParseUsername(bet.PlayerID), func(ctx context.Context) error {
			cvErr = s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: bet.PlayerID, GameKey: GameKey, OrderKey: bet.BetNo, Valid: float64(stored.ValidBetAmount) / scale})
			return nil
		})
		if lockErr != nil {
			logx.Infof("[sweep|cfa88|u=%s|k=%s] could not get the player lock, skipped: %v", bet.PlayerID, bet.BetNo, lockErr)
			continue
		}
		if cvErr != nil {
			logx.Errorf("[sweep|cfa88|u=%s|k=%s] confirming the valid bet failed, retried next tick: bet_no=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, cvErr)
			continue
		}
		if err := s.q.Dequeue(ctx, bet.PlayerID, bet.BetNo); err != nil {
			logx.Errorf("[sweep|cfa88|u=%s|k=%s] dequeue failed: %v", bet.PlayerID, bet.BetNo, err)
		}
		logx.Infof("[sweep|cfa88|u=%s|k=%s] valid bet confirmed: round=%s bet_no=%s valid_bet=%.2f", bet.PlayerID, bet.BetNo, stored.RoundNo, bet.BetNo, float64(stored.ValidBetAmount)/scale)
	}
}

// dropStale gives up on tickets whose valid bet never came within 24 hours.
func (s *VBSweeper) dropStale(ctx context.Context) {
	stale, err := s.q.Stale(ctx, s.now().Add(-maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|cfa88] scanning for stale valid-bet entries failed: %v", err)
		return
	}
	for _, pb := range stale {
		logx.Errorf("[sweep|cfa88|u=%s|k=%s] valid bet confirmation waited past the maximum age, dropped: bet_no=%s queued %s", pb.PlayerID, pb.BetNo, pb.BetNo, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
		if err := s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo); err != nil {
			logx.Errorf("[sweep|cfa88|u=%s|k=%s] dropping the entry failed: %v", pb.PlayerID, pb.BetNo, err)
		}
	}
}
