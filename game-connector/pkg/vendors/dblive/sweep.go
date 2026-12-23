package dblive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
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

// DBLive's settlements come from one place, /data/merchant/betHistoryRecord/v1, which only the Fetcher calls. It stores each settled
// bet locally (by its bet id); two consumers read that store, as in the legacy gateway:
//
//   - the settle sweeper (a sweep.Runner over SettleSource) settles the bets the betConfirm callback queued as open
//     (wallet:dblive:settle:pending) once the report shows them settled, in case the gamePayout callback never came;
//   - the VBSweeper confirms the valid bet that DBLive reports for the bets queued for it (wallet:dblive:vb_pending): every bet a
//     payout or the settle sweeper settled.
const (
	FetchInterval = 30 * time.Second
	SettleTick    = 30 * time.Second
	VBTick        = 5 * time.Second
	maxAge        = 24 * time.Hour
	scanBatch     = 500
	tickExpiry    = 3 * time.Minute
	overlapSec    = int64(2)
	// reportOverlap steps the report window back, to catch bets DBLive recalculated.
	reportOverlap = 40
	// reportDelay is how old a report window's end must be: the vendor's data comes about 30 seconds late.
	reportDelay = 40
	pageGap     = 300 * time.Millisecond // stays within the 4 requests per 10 seconds limit

	// scale is the cents the stored bet data is kept in (the legacy DbliveScale).
	scale = 100

	// Currency is the fallback when the player's wallet currency is unknown.
	Currency = "USDT"

	// Legacy Redis keys. The settle sweeper's queue has a cursor key of its own: the real cursor (wallet:dblive:settle:cursor) is the
	// Fetcher's, so the runner must not write it.
	SettlePendingKey    = "wallet:dblive:settle:pending"
	SettleRunnerKey     = "wallet:dblive:settle:runner_cursor"
	ValidPendingKey     = "wallet:dblive:vb_pending"
	ValidCursorKey      = "wallet:dblive:vb_cursor"
	storedBetPrefix     = "wallet:dblive:betdata:"
	storedBetTTLSeconds = 48 * 60 * 60

	statusWon    = 1
	statusLost   = 2
	statusRefund = 3
)

// Queues are the queues of DBLive: Settle is the runner's view of the open bets, Fetch the same bets with the real cursor, Valid the
// valid-bet queue.
type Queues struct{ Settle, Fetch, Valid *sweep.Queue }

func NewQueues(rds *redis.Redis) Queues {
	return Queues{
		Settle: sweep.NewQueueKeys(rds, SettlePendingKey, SettleRunnerKey),
		Fetch:  sweep.NewQueue(rds, "dblive"), // wallet:dblive:settle:pending and wallet:dblive:settle:cursor
		Valid:  sweep.NewQueueKeys(rds, ValidPendingKey, ValidCursorKey),
	}
}

// StoredBet is one bet of the report the Fetcher stored.
type StoredBet struct {
	PlayerID       string `json:"player_id"`
	RoundNo        string `json:"round_no"`
	BetAmount      int64  `json:"bet_amount"`       // cents
	WinAmount      int64  `json:"win_amount"`       // cents, the gross payout; 0 for a loss
	ValidBetAmount int64  `json:"valid_bet_amount"` // cents, as DBLive reports it (0 for a cancel, skip or tie)
	Status         int    `json:"status"`
	GameTypeID     string `json:"game_type_id"`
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

// intID is the wallet order id of a bet: the order cache under the stripped name (or the fast path made at bet time), else the cache
// under the prefixed name DBLive's own login names carry, which is how the callbacks recorded it.
func intID(ctx context.Context, o BetOrders, prefix, player, betNo string) int64 {
	if id := o.IntID(ctx, player, betNo); id > 0 {
		return id
	}
	return o.IntID(ctx, prefix+player, betNo)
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

func (s *SettleSource) Name() string    { return "dblive" }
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
			logx.WithContext(ctx).Infof("[sweep|dblive|u=%s|k=%s] reading the stored bet failed bet_no=%s: %v", pb.PlayerID, pb.BetNo, pb.BetNo, err)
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
		item := sweep.Item{BetNo: pb.BetNo, Outcome: outcome, Bet: bet, Credit: credit, After: s.after(stored.PlayerID, stored.RoundNo, credit, outcome)}
		key := stored.PlayerID + "|" + stored.RoundNo + "|" + stored.GameTypeID
		if i, ok := byKey[key]; ok {
			rounds[i].Items = append(rounds[i].Items, item)
			continue
		}
		byKey[key] = len(rounds)
		rounds = append(rounds, sweep.Round{PlayerID: stored.PlayerID, RoundNo: stored.RoundNo, GameKey: stored.GameTypeID, Items: []sweep.Item{item}})
	}
	return rounds, cursor, nil
}

// after is what the legacy sweeper did once a bet was settled: queue it for its valid bet (a retried queue rather than an inline
// call), and record the payout under the bet's id.
func (s *SettleSource) after(player, round string, credit float64, outcome sweep.Outcome) func(context.Context, sweep.Item, *walletflow.Balance) {
	return func(ctx context.Context, it sweep.Item, bal *walletflow.Balance) {
		if err := s.vq.Enqueue(ctx, player, it.BetNo); err != nil {
			logx.WithContext(ctx).Infof("[sweep|dblive|u=%s|k=%s] queueing the valid bet failed (ignored): bet_no=%s: %v", player, it.BetNo, it.BetNo, err)
		}
		status := 2
		switch outcome {
		case sweep.Won:
			status = 3
		case sweep.Lost:
			status = 4
		}
		var prior int64
		if bet, _ := s.orders.ByTransID(ctx, player, it.BetNo); bet != nil {
			prior = bet.BalanceNew // the balance after the bet is the balance before the payout
		}
		s.orders.Save(ctx, &orders.Info{
			TransId: it.BetNo, OrderID: round, RoundID: round, UserID: player, Amount: money.ToMinor(credit),
			TransType: "payout", GameKey: GameKey, Balance: prior, BalanceNew: bal.Minor, CreateTime: s.now(), Status: status,
			IntTransId: s.newID(), WalletLogId: strconv.FormatInt(bal.OrderID, 10),
		}, nil, nil, "")
	}
}

// ---- Fetcher --------------------------------------------------------------------------------------

type betHistoryReq struct {
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
	PageIndex int    `json:"pageIndex"`
	Timestamp int64  `json:"timestamp"`
}

type betRecord struct {
	ID             int64   `json:"id"`         // unique bet id (stable across recalculations)
	PlayerName     string  `json:"playerName"` // with the merchant prefix
	GameTypeID     int64   `json:"gameTypeId"` // matches the betConfirm callback
	BetAmount      float64 `json:"betAmount"`
	ValidBetAmount float64 `json:"validBetAmount"` // 0 for a cancel, skip or tie
	NetAmount      float64 `json:"netAmount"`      // positive a win, negative a loss, 0 a cancel or tie
	PayAmount      float64 `json:"payAmount"`      // betAmount + netAmount
	BetStatus      int     `json:"betStatus"`      // 0 unsettled, 1 settled, 2 cancelled by the user
	BetFlag        int     `json:"betFlag"`        // 0 normal, 1 skip, 2 cancelled, 4 recalculated (tournament: 3 cancel, 5 forfeit)
	RoundNo        string  `json:"roundNo"`
	Currency       string  `json:"currency"`
}

type betHistoryResp struct {
	Code    string `json:"code"` // "200" on success
	Message string `json:"message"`
	Data    struct {
		PageSize    int         `json:"pageSize"`
		PageIndex   int         `json:"pageIndex"`
		TotalRecord int         `json:"totalRecord"`
		TotalPage   int         `json:"totalPage"`
		Record      []betRecord `json:"record"`
	} `json:"data"`
}

// cstZone is Beijing time (GMT+8), the zone of every time range of the data API.
var cstZone = time.FixedZone("CST", 8*3600)

type fetched struct {
	player, round, betNo string
	bet, win, valid      int64
	status               int
	gameType             string
}

// Fetcher polls the bet history and stores the settled bets. It is the only component that calls the vendor.
type Fetcher struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	store  *Store
	q      Queues
	orders BetOrders
	tl     TickLock
	now    func() time.Time
	sleep  func(d time.Duration)

	cancel context.CancelFunc
	done   chan struct{}
}

func NewFetcher(cfg *vendorcfg.Store, h call.HTTPDoer, st *Store, q Queues, o BetOrders, tl TickLock) *Fetcher {
	return &Fetcher{cfg: cfg, http: h, store: st, q: q, orders: o, tl: tl, now: time.Now, sleep: time.Sleep, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (f *Fetcher) Start() {
	defer close(f.done)
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|dblive] bet history fetcher started, every %v", FetchInterval)
	t := time.NewTicker(FetchInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|dblive] bet history fetcher stopped")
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
	unlock, ok := f.tl.TryLock(ctx, "rs:gc:sweep:dblive:fetch", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	f.fetch(ctx)
}

func (f *Fetcher) fetch(ctx context.Context) {
	cfg, err := vendorcfg.Load[Config](ctx, f.cfg, Code)
	if err != nil {
		logx.Errorf("[sweep|dblive] settings unavailable: %v", err)
		return
	}
	cursor, err := f.q.Fetch.Cursor(ctx)
	if err != nil {
		logx.Errorf("[sweep|dblive] reading the cursor failed: %v", err)
		return
	}
	if cursor == 0 {
		cursor = f.bootstrap(ctx)
	}
	rounds, newCursor, err := f.settled(ctx, cfg, cursor)
	if err != nil {
		logx.Errorf("[sweep|dblive] fetching the settled bets failed, the cursor stays: %v", err)
		return
	}
	stored, queued := 0, 0
	for _, r := range rounds {
		if err := f.store.Put(ctx, r.betNo, StoredBet{PlayerID: r.player, RoundNo: r.round, BetAmount: r.bet, WinAmount: r.win, ValidBetAmount: r.valid, Status: r.status, GameTypeID: r.gameType}); err != nil {
			logx.Infof("[sweep|dblive|u=%s|k=%s] storing the bet failed bet_no=%s: %v", r.player, r.betNo, r.betNo, err)
			continue
		}
		stored++
		// self-heal: this settled bet is queued for its valid bet whether or not the payout callback's own enqueue worked (the queue keeps
		// a member's first enqueue time). Only if the order id resolves, so a bet the sweeper could never confirm is not queued.
		if intID(ctx, f.orders, cfg.Prefix(), r.player, r.betNo) > 0 {
			if err := f.q.Valid.Enqueue(ctx, r.player, r.betNo); err != nil {
				logx.Infof("[sweep|dblive|u=%s|k=%s] self-heal queueing of the valid bet failed bet_no=%s: %v", r.player, r.betNo, r.betNo, err)
			} else {
				queued++
			}
		}
	}
	save := max(newCursor-overlapSec, cursor)
	if err := f.q.Fetch.SetCursor(ctx, save); err != nil {
		logx.Errorf("[sweep|dblive] saving the cursor failed: %v", err)
	}
	if stored > 0 {
		logx.Infof("[sweep|dblive] bet data stored: bets=%d cursor=%d->%d valid bets queued=%d", stored, cursor, save, queued)
	}
}

// bootstrap picks a cursor when none was saved: just before the oldest queued bet, never more than a day back; with nothing queued,
// now.
func (f *Fetcher) bootstrap(ctx context.Context) int64 {
	now := f.now().Unix()
	ms, ok, err := f.q.Fetch.EarliestMs(ctx)
	if err != nil || !ok {
		return now
	}
	return max(ms/1000-overlapSec, now-int64(maxAge/time.Second))
}

// settled asks the bet history for the window [cursor-40s, cursor+30min] (the API's maximum), capped at 40 seconds before now (the
// vendor's data is about 30 seconds late), and returns the settled bets with the cursor to continue from.
func (f *Fetcher) settled(ctx context.Context, cfg Config, from int64) ([]fetched, int64, error) {
	startSec := from - reportOverlap // catches recalculations
	endSec := startSec + 30*60
	if limit := f.now().Unix() - reportDelay; endSec > limit {
		endSec = limit
	}
	if startSec >= endSec {
		return nil, from, nil // the data is not old enough yet: the cursor holds
	}
	startStr := time.Unix(startSec, 0).In(cstZone).Format("2006-01-02 15:04:05")
	endStr := time.Unix(endSec, 0).In(cstZone).Format("2006-01-02 15:04:05")
	prefix := cfg.Prefix()

	var out []fetched
	for page := 1; ; page++ {
		resp, err := f.page(ctx, cfg, betHistoryReq{StartTime: startStr, EndTime: endStr, PageIndex: page, Timestamp: f.now().UnixMilli()})
		if err != nil {
			return nil, from, fmt.Errorf("betHistory request failed (page=%d): %v", page, err)
		}
		for _, rec := range resp.Data.Record {
			player := rec.PlayerName
			if strings.HasPrefix(strings.ToLower(rec.PlayerName), prefix) {
				player = rec.PlayerName[len(prefix):]
			}
			if player == "" {
				continue
			}
			var status int
			switch {
			case rec.BetStatus == 1 && rec.ValidBetAmount == 0 && rec.NetAmount == 0:
				// settled but a tie, skip or cancelled round: the stake goes back
				status = statusRefund
			case rec.BetStatus == 1 && rec.NetAmount > 0:
				status = statusWon
			case rec.BetStatus == 1:
				status = statusLost
			case rec.BetStatus == 2:
				status = statusRefund // cancelled by the user
			default:
				continue // betStatus 0: not settled
			}
			betNo := strconv.FormatInt(rec.ID, 10)
			gameType := GameKey
			if rec.GameTypeID != 0 {
				gameType = strconv.FormatInt(rec.GameTypeID, 10)
			}
			// DBLive reports the valid bet itself (0 is believed): no bet legs, no hedge computation
			item := fetched{
				player: player, round: rec.RoundNo, betNo: betNo, bet: int64(rec.BetAmount * scale), win: int64(rec.PayAmount * scale),
				valid: int64(rec.ValidBetAmount * scale), status: status, gameType: gameType,
			}
			out = append(out, item)
		}
		if page >= resp.Data.TotalPage || len(resp.Data.Record) == 0 {
			break
		}
		f.sleep(pageGap)
	}
	return out, endSec, nil
}

// page posts one page of the bet history: AES encrypted, as the data API wants. The server wants merchantCode and pageIndex as
// exact-case HTTP headers AND merchantCode inside the envelope, so the headers are set by direct map assignment: Header.Set would send
// "Merchantcode".
func (f *Fetcher) page(ctx context.Context, cfg Config, payload betHistoryReq) (*betHistoryResp, error) {
	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal the request: %v", err)
	}
	enc, err := aesECBBase64(string(plain), cfg.AesKey)
	if err != nil {
		return nil, fmt.Errorf("encrypt: %v", err)
	}
	env, err := json.Marshal(map[string]any{"merchantCode": cfg.MerchantCode, "signature": md5Upper(string(plain) + cfg.Md5Key), "params": enc})
	if err != nil {
		return nil, fmt.Errorf("marshal the envelope: %v", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.DataURL+"/data/merchant/betHistoryRecord/v1", bytes.NewReader(env))
	if err != nil {
		return nil, fmt.Errorf("build the request: %v", err)
	}
	req.Header["Content-Type"] = []string{"application/json"}
	req.Header["merchantCode"] = []string{cfg.MerchantCode}
	req.Header["pageIndex"] = []string{strconv.Itoa(payload.PageIndex)}
	resp, err := f.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read the response: %v", err)
	}
	var out betHistoryResp
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parse the response: %v", err)
	}
	if out.Code != "200" {
		return nil, fmt.Errorf("vendor code %s: %s", out.Code, out.Message)
	}
	return &out, nil
}

// ---- valid bet sweeper ----------------------------------------------------------------------------

// The sockets of the VBSweeper. *walletflow.Flow implements Settler.
type Settler interface {
	WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
	ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
}

var _ Settler = (*walletflow.Flow)(nil)

// VBSweeper confirms the valid bet DBLive reports for the queued bets, once the Fetcher has stored it. (The legacy comment says
// "ResettleOrder", but the call is a confirm of the valid amount.)
type VBSweeper struct {
	cfg    *vendorcfg.Store
	store  *Store
	q      *sweep.Queue
	w      Settler
	orders BetOrders
	tl     TickLock
	now    func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewVBSweeper(cfg *vendorcfg.Store, st *Store, q Queues, w Settler, o BetOrders, tl TickLock) *VBSweeper {
	return &VBSweeper{cfg: cfg, store: st, q: q.Valid, w: w, orders: o, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *VBSweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|dblive] valid bet sweeper started, every %v", VBTick)
	t := time.NewTicker(VBTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|dblive] valid bet sweeper stopped")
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
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:dblive:vb", tickExpiry)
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
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		logx.Errorf("[sweep|dblive] settings unavailable: %v", err)
		return
	}
	bets, err := s.q.Stale(ctx, math.MaxInt64, scanBatch)
	if err != nil {
		logx.Errorf("[sweep|dblive] scanning the valid-bet queue failed: %v", err)
		return
	}
	waiting := 0
	for _, bet := range bets {
		stored, ok, err := s.store.Get(ctx, bet.BetNo)
		if err != nil {
			logx.Infof("[sweep|dblive|u=%s|k=%s] reading the stored bet failed bet_no=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, err)
			continue
		}
		if !ok {
			waiting++
			continue // the Fetcher has not written this window yet: next tick
		}
		orderID := intID(ctx, s.orders, cfg.Prefix(), bet.PlayerID, bet.BetNo)
		if orderID == 0 {
			logx.Infof("[sweep|dblive|u=%s|k=%s] cannot resolve the order id (prefix differs or expired), retried next tick: bet_no=%s", bet.PlayerID, bet.BetNo, bet.BetNo)
			continue
		}
		var cvErr error
		lockErr := s.w.WithUser(ctx, walletflow.ParseUsername(bet.PlayerID), func(ctx context.Context) error {
			cvErr = s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: bet.PlayerID, GameKey: stored.GameTypeID, OrderKey: bet.BetNo, OrderID: orderID, Valid: float64(stored.ValidBetAmount) / scale})
			return nil
		})
		if lockErr != nil {
			logx.Infof("[sweep|dblive|u=%s|k=%s] could not get the player lock, skipped: %v", bet.PlayerID, bet.BetNo, lockErr)
			continue
		}
		if cvErr != nil {
			logx.Errorf("[sweep|dblive|u=%s|k=%s] confirming the valid bet failed, retried next tick: bet_no=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, cvErr)
			continue
		}
		if err := s.q.Dequeue(ctx, bet.PlayerID, bet.BetNo); err != nil {
			logx.Errorf("[sweep|dblive|u=%s|k=%s] dequeue failed: %v", bet.PlayerID, bet.BetNo, err)
		}
		logx.Infof("[sweep|dblive|u=%s|k=%s] valid bet confirmed: round=%s bet_no=%s valid_bet=%.2f", bet.PlayerID, bet.BetNo, stored.RoundNo, bet.BetNo, float64(stored.ValidBetAmount)/scale)
	}
	if waiting > 0 {
		logx.Infof("[sweep|dblive] %d bets wait for their data to be stored, retried next tick", waiting)
	}
}

// dropStale gives up on bets whose valid bet never came within 24 hours.
func (s *VBSweeper) dropStale(ctx context.Context) {
	stale, err := s.q.Stale(ctx, s.now().Add(-maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|dblive] scanning for stale valid-bet entries failed: %v", err)
		return
	}
	for _, pb := range stale {
		logx.Errorf("[sweep|dblive|u=%s|k=%s] valid bet confirmation waited past the maximum age (%v), dropped: bet_no=%s queued %s", pb.PlayerID, pb.BetNo, maxAge, pb.BetNo, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
		if err := s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo); err != nil {
			logx.Errorf("[sweep|dblive|u=%s|k=%s] dropping the entry failed: %v", pb.PlayerID, pb.BetNo, err)
		}
	}
}
