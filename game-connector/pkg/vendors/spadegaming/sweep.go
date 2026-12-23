package spadegaming

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// SpadeGaming fishing: the type-1 transfer is the buy-in, not the turnover, so the payout callback queues the bet instead of
// confirming the stake. Two background services finish the job, as in the legacy gateway:
//
//   - Fetcher pulls getBetHistory forward by a cursor and stores the betAmount of every completed fishing ticket by its referenceId
//     (the bet's transferId);
//   - Sweeper confirms the valid bet of the queued bets as the sum of their stored tickets.
//
// Neither is the generic sweep.Runner: there is no settlement to make, only a valid turnover to confirm.
const (
	FetchInterval = 60 * time.Second
	SweepInterval = 60 * time.Second
	maxAge        = 24 * time.Hour
	scanBatch     = 500
	tickExpiry    = 3 * time.Minute

	// getBetHistory rules (spec v1.7 4.4.1): query up to a short lag ago, contiguous non-overlapping windows, never more than 2 hours,
	// one request at a time.
	historyLag     = time.Minute // the spec recommends 3 minutes, but staging returns a ticket about 5 seconds after the payout
	minWindow      = time.Minute
	maxWindow      = 2 * time.Hour
	bootstrapBack  = 30 * time.Minute
	pageGap        = time.Second
	maxPagesPerRun = 200

	// PendingKey and CursorKey are the legacy Redis keys of the queue of fishing bets waiting for their valid turnover. The cursor
	// of the queue is unused (the history cursor is HistoryCursorKey).
	PendingKey        = "wallet:spadegaming:vb_pending"
	CursorKey         = "wallet:spadegaming:vb_queue_cursor"
	HistoryCursorKey  = "wallet:spadegaming:hist_cursor"
	ticketsKeyPrefix  = "wallet:spadegaming:tickets:"
	ticketsTTLSeconds = 48 * 60 * 60

	historyTimeLayout = "20060102T150405"
)

// sgZone is the wall clock of SpadeGaming's history dates (GMT+8, verified on staging), not UTC.
var sgZone = time.FixedZone("GMT+8", 8*3600)

// ---- tickets and cursor ---------------------------------------------------------------------------

// StoreTicket records one completed ticket's betAmount under its bet. It is keyed by ticket id, so fetching a ticket again never
// counts it twice.
func (s *State) StoreTicket(ctx context.Context, referenceID string, ticketID int64, betAmount float64) error {
	key := ticketsKeyPrefix + referenceID
	if err := s.rds.HsetCtx(ctx, key, strconv.FormatInt(ticketID, 10), strconv.FormatFloat(betAmount, 'f', -1, 64)); err != nil {
		return err
	}
	return s.rds.ExpireCtx(ctx, key, ticketsTTLSeconds)
}

// Turnover is the summed betAmount of the bet's stored tickets; ok is false when there are none yet.
func (s *State) Turnover(ctx context.Context, referenceID string) (sum float64, ok bool, err error) {
	m, err := s.rds.HgetallCtx(ctx, ticketsKeyPrefix+referenceID)
	if err != nil {
		return 0, false, err
	}
	for _, v := range m {
		if f, perr := strconv.ParseFloat(v, 64); perr == nil {
			sum += f
		}
	}
	return sum, len(m) > 0, nil
}

// HistoryCursor is the end of the last history window already fetched (unix ms).
func (s *State) HistoryCursor(ctx context.Context) (int64, bool) {
	v, err := s.rds.GetCtx(ctx, HistoryCursorKey)
	if err != nil || v == "" {
		return 0, false
	}
	ms, perr := strconv.ParseInt(v, 10, 64)
	return ms, perr == nil && ms > 0
}

func (s *State) SetHistoryCursor(ctx context.Context, ms int64) error {
	return s.rds.SetCtx(ctx, HistoryCursorKey, strconv.FormatInt(ms, 10))
}

// TickLock is the cluster lock of a tick. *lock.Locker implements it.
type TickLock interface {
	TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
}

// ---- Fetcher --------------------------------------------------------------------------------------

type historyReq struct {
	MerchantCode string `json:"merchantCode"`
	SerialNo     string `json:"serialNo"`
	BeginDate    string `json:"beginDate"`
	EndDate      string `json:"endDate"`
	PageIndex    int    `json:"pageIndex"`
}

type ticket struct {
	TicketID    int64   `json:"ticketId"`
	ReferenceID string  `json:"referenceId"`
	GameCode    string  `json:"gameCode"`
	CategoryID  string  `json:"categoryId"`
	BetAmount   float64 `json:"betAmount"`
	Completed   bool    `json:"completed"`
}

type historyRsp struct {
	Code      int      `json:"code"`
	Msg       string   `json:"msg"`
	PageCount int      `json:"pageCount"`
	List      []ticket `json:"list"`
}

// Fetcher pulls getBetHistory forward by cursor and stores the completed fishing tickets.
type Fetcher struct {
	cfg   *vendorcfg.Store
	http  call.HTTPDoer
	state *State
	tl    TickLock
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration)

	cancel context.CancelFunc
	done   chan struct{}
}

func NewFetcher(cfg *vendorcfg.Store, h call.HTTPDoer, st *State, tl TickLock) *Fetcher {
	return &Fetcher{cfg: cfg, http: h, state: st, tl: tl, now: time.Now, sleep: pause, done: make(chan struct{})}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (f *Fetcher) Start() {
	defer close(f.done)
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|spadegaming] bet history fetcher started, every %v", FetchInterval)
	t := time.NewTicker(FetchInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|spadegaming] bet history fetcher stopped")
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
	unlock, ok := f.tl.TryLock(ctx, "rs:gc:sweep:spadegaming:fetch", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	f.fetch(ctx)
}

func (f *Fetcher) fetch(ctx context.Context) {
	cfg, err := vendorcfg.Load[Config](ctx, f.cfg, Code)
	if err != nil || cfg.ApiURL == "" || cfg.MerchantCode == "" {
		return
	}
	end := f.now().Add(-historyLag)
	begin := end.Add(-bootstrapBack)
	if ms, ok := f.state.HistoryCursor(ctx); ok {
		begin = time.UnixMilli(ms)
	}
	if end.Sub(begin) < minWindow {
		return
	}
	if end.Sub(begin) > maxWindow {
		end = begin.Add(maxWindow) // catch up over several runs
	}

	stored := 0
	for page := 1; page <= maxPagesPerRun; page++ {
		rsp, err := f.history(ctx, cfg, begin, end, page)
		if err != nil {
			logx.Errorf("[sweep|spadegaming] getBetHistory failed, the cursor stays window=%s~%s page=%d: %v",
				begin.In(sgZone).Format(historyTimeLayout), end.In(sgZone).Format(historyTimeLayout), page, err)
			return
		}
		for _, t := range rsp.List {
			if !t.Completed || t.ReferenceID == "" || !(IsFishing(t.GameCode) || t.CategoryID == "FH") {
				continue
			}
			// idempotent per ticketId, so a retried window never counts twice
			if err := f.state.StoreTicket(ctx, t.ReferenceID, t.TicketID, t.BetAmount); err != nil {
				logx.Errorf("[sweep|spadegaming|k=%s] storing the ticket failed ticket=%d: %v", t.ReferenceID, t.TicketID, err)
				return
			}
			stored++
		}
		if page >= rsp.PageCount {
			break
		}
		f.sleep(ctx, pageGap)
	}
	if err := f.state.SetHistoryCursor(ctx, end.UnixMilli()); err != nil {
		logx.Errorf("[sweep|spadegaming] saving the cursor failed: %v", err)
		return
	}
	if stored > 0 {
		logx.Infof("[sweep|spadegaming] history fetched window=%s~%s fishingTickets=%d",
			begin.In(sgZone).Format(historyTimeLayout), end.In(sgZone).Format(historyTimeLayout), stored)
	}
}

// history calls getBetHistory (4.4.1) for [begin, end]; pageIndex starts at 1.
func (f *Fetcher) history(ctx context.Context, cfg Config, begin, end time.Time, page int) (*historyRsp, error) {
	body, err := json.Marshal(historyReq{
		MerchantCode: cfg.MerchantCode,
		SerialNo:     strings.ReplaceAll(uuid.New().String(), "-", ""),
		BeginDate:    begin.In(sgZone).Format(historyTimeLayout),
		EndDate:      end.In(sgZone).Format(historyTimeLayout),
		PageIndex:    page,
	})
	if err != nil {
		return nil, err
	}
	status, raw, err := call.Do(ctx, f.http, "POST", cfg.ApiURL, body, map[string]string{
		"API": "getBetHistory", "DataType": "JSON", "Digest": Digest(body, cfg.SecretKey), "Content-Type": "application/json",
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("http status %d", status)
	}
	var rsp historyRsp
	if err := json.Unmarshal(raw, &rsp); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	if rsp.Code != 0 {
		return nil, fmt.Errorf("code=%d msg=%s", rsp.Code, rsp.Msg)
	}
	return &rsp, nil
}

// ---- Sweeper --------------------------------------------------------------------------------------

// The sockets of the sweeper. *walletflow.Flow and *orders.Store implement them.
type (
	Settler interface {
		WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
		ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
	}
	BetOrders interface {
		ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
	}
)

var _ Settler = (*walletflow.Flow)(nil)

// Sweeper confirms the valid bet of queued fishing bets from their stored tickets.
type Sweeper struct {
	state *State
	q     *sweep.Queue
	w     Settler
	o     BetOrders
	tl    TickLock
	now   func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewSweeper(st *State, q *sweep.Queue, w Settler, o BetOrders, tl TickLock) *Sweeper {
	return &Sweeper{state: st, q: q, w: w, o: o, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *Sweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|spadegaming] valid bet sweeper started, every %v", SweepInterval)
	t := time.NewTicker(SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|spadegaming] valid bet sweeper stopped")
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
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:spadegaming:vb", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	s.enrich(ctx)
	s.dropStale(ctx)
}

func (s *Sweeper) enrich(ctx context.Context) {
	bets, err := s.q.Stale(ctx, math.MaxInt64, scanBatch) // every queued bet
	if err != nil {
		logx.Errorf("[sweep|spadegaming] %v", err)
		return
	}
	for _, bet := range bets {
		sum, ok, err := s.state.Turnover(ctx, bet.BetNo)
		if err != nil {
			logx.Infof("[sweep|spadegaming|u=%s|k=%s] reading the stored tickets failed: %v", bet.PlayerID, bet.BetNo, err)
			continue
		}
		if !ok {
			continue // the ticket is not fetched yet
		}
		orig, _ := s.o.ByTransID(ctx, bet.PlayerID, bet.BetNo)
		if orig == nil {
			logx.Infof("[sweep|spadegaming|u=%s|k=%s] no bet order found, skipped", bet.PlayerID, bet.BetNo)
			continue
		}
		buyIn := money.ToYuan(orig.Amount)
		// ConfirmValid refuses a valid amount above the order amount (the buy-in)
		valid := math.Max(0, math.Min(sum, buyIn))

		var cvErr error
		lockErr := s.w.WithUser(ctx, walletflow.ParseUsername(bet.PlayerID), func(ctx context.Context) error {
			cvErr = s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: bet.PlayerID, GameKey: orig.GameKey, OrderKey: bet.BetNo, Valid: valid})
			return nil
		})
		if lockErr != nil {
			logx.Infof("[sweep|spadegaming|u=%s|k=%s] could not get the player lock, skipped: %v", bet.PlayerID, bet.BetNo, lockErr)
			continue
		}
		if cvErr != nil {
			logx.Errorf("[sweep|spadegaming|u=%s|k=%s] confirming the valid bet failed, retried next tick: %v", bet.PlayerID, bet.BetNo, cvErr)
			continue
		}
		if err := s.q.Dequeue(ctx, bet.PlayerID, bet.BetNo); err != nil {
			logx.Errorf("[sweep|spadegaming|u=%s|k=%s] dequeue failed: %v", bet.PlayerID, bet.BetNo, err)
		}
		logx.Infof("[sweep|spadegaming|u=%s|k=%s] valid bet confirmed game=%s valid=%.4f buyin=%.4f", bet.PlayerID, bet.BetNo, orig.GameKey, valid, buyIn)
	}
}

// dropStale drops bets whose ticket never showed up within 24 hours, so the queue cannot grow forever.
func (s *Sweeper) dropStale(ctx context.Context) {
	stale, err := s.q.Stale(ctx, s.now().Add(-maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|spadegaming] scanning for stale bets failed: %v", err)
		return
	}
	for _, pb := range stale {
		logx.Errorf("[sweep|spadegaming|u=%s|k=%s] valid bet confirmation timed out, dropped: queued %s", pb.PlayerID, pb.BetNo, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
		_ = s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo)
	}
}
