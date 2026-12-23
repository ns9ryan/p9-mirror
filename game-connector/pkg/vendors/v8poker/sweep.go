package v8poker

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

// V8 Poker's settle callback may carry no valid bet (or the confirm made while handling it fails), and the valid bet is write-once.
// The callback then records which game the order belongs to (OrderMeta) and queues the order (wallet:v8poker:vb_pending, the legacy
// key). Two background services finish the job, as in the legacy gateway:
//
//   - Fetcher pulls S6 getRecordHandle forward by a cursor and stores every bet slip by its GameID (the gameNo the callbacks carry);
//     it also queues, by itself, the settled bets that the slips match;
//   - Sweeper confirms the valid bet (CellScore) of the queued orders from the stored slips.
//
// Neither is the generic sweep.Runner: there is no settlement to make, only a valid bet to confirm.
const (
	FetchInterval = 2 * time.Minute
	SweepInterval = 10 * time.Second
	// firstFetchDelay is how long the fetcher waits after it starts before its first pull.
	firstFetchDelay = 5 * time.Second
	maxAge          = 24 * time.Hour
	scanBatch       = 500
	tickExpiry      = 3 * time.Minute

	// PendingKey and CursorKey are the legacy Redis keys of the queue; the queue's cursor is unused (the record cursor is
	// RecordCursorKey), the key only keeps the queue's shape.
	PendingKey      = "wallet:v8poker:vb_pending"
	CursorKey       = "wallet:v8poker:vb_queue_cursor"
	RecordCursorKey = "wallet:v8poker:record:cursor"
	betDataPrefix   = "wallet:v8poker:betdata:"
	orderMetaPrefix = "wallet:v8poker:ordermeta:"
	cacheTTLSeconds = 48 * 60 * 60
	cursorTTL       = 7 * 24 * 60 * 60

	// S6 pulls: each spans at most about 5 minutes; the lag keeps endTime behind "now".
	recordWindowSeconds  = 4*60 + 50
	recordLagSeconds     = 5 * 60
	recordOverlapSeconds = 30

	// V8 error codes of getRecordHandle.
	errTooFrequent = 43
	// errNoRecord: vendor-confirmed, no slips in [startTime, endTime]; treated as empty.
	errNoRecord = 16
	// errTimeRangeExceeded ("the channel pulled data beyond the time range" in V8's error appendix): the window fell outside what the
	// vendor will serve (the fetcher fell behind by more than its lookback). The data of that window is gone for good, so the cursor
	// moves past it instead of retrying it for ever.
	errTimeRangeExceeded = 24
)

var cstZone = time.FixedZone("CST", 8*3600)

// ---- state: slips, order meta, cursor -------------------------------------------------------------

// State keeps V8's bet slips, the link from an order to its gameNo, and the record cursor, under the legacy keys.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

// StoredRound is a row of S6 getRecordHandle by GameID.
type StoredRound struct {
	GameID    string  `json:"game_id"`
	PlayerID  string  `json:"player_id"`
	KindID    string  `json:"kind_id"`
	CellScore float64 `json:"cell_score"`
	AllBet    float64 `json:"all_bet"`
	Profit    float64 `json:"profit"`
	Revenue   float64 `json:"revenue"`
	GameEndAt string  `json:"game_end_at"`
}

// OrderMeta links a seamless orderId to its gameNo for the match with S6.
type OrderMeta struct {
	PlayerID string `json:"player_id"`
	OrderID  string `json:"order_id"`
	RoundNo  string `json:"round_no"`
	KindID   string `json:"kind_id"`
}

func (s *State) put(ctx context.Context, key string, v any, ttlSeconds int) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.rds.SetexCtx(ctx, key, string(b), ttlSeconds)
}

func (s *State) get(ctx context.Context, key string, dst any) (bool, error) {
	v, err := s.rds.GetCtx(ctx, key)
	if errors.Is(err, redis.Nil) || (err == nil && v == "") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(v), dst)
}

func (s *State) StoreMeta(ctx context.Context, m OrderMeta) error {
	return s.put(ctx, orderMetaPrefix+m.OrderID, m, cacheTTLSeconds)
}

func (s *State) Meta(ctx context.Context, orderID string) (*OrderMeta, bool, error) {
	var m OrderMeta
	ok, err := s.get(ctx, orderMetaPrefix+orderID, &m)
	if !ok || err != nil {
		return nil, false, err
	}
	return &m, true, nil
}

func (s *State) StoreRound(ctx context.Context, r StoredRound) error {
	return s.put(ctx, betDataPrefix+r.GameID, r, cacheTTLSeconds)
}

func (s *State) Round(ctx context.Context, gameID string) (*StoredRound, bool, error) {
	var r StoredRound
	ok, err := s.get(ctx, betDataPrefix+gameID, &r)
	if !ok || err != nil {
		return nil, false, err
	}
	return &r, true, nil
}

// Cursor is the end of the last window pulled (unix seconds); 0 when none was saved yet.
func (s *State) Cursor(ctx context.Context) (int64, error) {
	v, err := s.rds.GetCtx(ctx, RecordCursorKey)
	if err != nil || v == "" {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}

func (s *State) SetCursor(ctx context.Context, sec int64) error {
	return s.rds.SetexCtx(ctx, RecordCursorKey, strconv.FormatInt(sec, 10), cursorTTL)
}

// TickLock is the cluster lock of a tick. *lock.Locker implements it.
type TickLock interface {
	TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
}

// NormalizeAccount strips the agent prefix ("<agent>_") V8 puts before an account.
func NormalizeAccount(accounts, agent string) string {
	accounts = strings.TrimSpace(accounts)
	if agent == "" {
		return accounts
	}
	return strings.TrimPrefix(accounts, agent+"_")
}

// ---- S6 getRecordHandle ---------------------------------------------------------------------------

// Record is one S6 bet slip.
type Record struct {
	GameID        string  `json:"GameID"`
	Accounts      string  `json:"Accounts"`
	ServerID      int     `json:"ServerID"`
	KindID        int     `json:"KindID"`
	TableID       int     `json:"TableID"`
	ChairID       int     `json:"ChairID"`
	UserCount     int     `json:"UserCount"`
	CellScore     float64 `json:"CellScore"`
	AllBet        float64 `json:"AllBet"`
	Profit        float64 `json:"Profit"`
	Revenue       float64 `json:"Revenue"`
	GameStartTime string  `json:"GameStartTime"`
	GameEndTime   string  `json:"GameEndTime"`
	ChannelID     int     `json:"ChannelID"`
	LineCode      string  `json:"LineCode"`
}

type recordHandleResp struct {
	M string           `json:"m"`
	S int              `json:"s"`
	D recordHandleData `json:"d"`
}

type recordHandleData struct {
	Code  int             `json:"code"`
	Count int             `json:"count"`
	List  json.RawMessage `json:"list"` // V8 returns a columnar object, not []Record
}

// recordListColumns is V8's S6 list shape: each field is an array aligned by index.
type recordListColumns struct {
	GameID        []string  `json:"GameID"`
	Accounts      []string  `json:"Accounts"`
	ServerID      []int     `json:"ServerID"`
	KindID        []int     `json:"KindID"`
	TableID       []int     `json:"TableID"`
	ChairID       []int     `json:"ChairID"`
	UserCount     []int     `json:"UserCount"`
	CellScore     []float64 `json:"CellScore"`
	AllBet        []float64 `json:"AllBet"`
	Profit        []float64 `json:"Profit"`
	Revenue       []float64 `json:"Revenue"`
	GameStartTime []string  `json:"GameStartTime"`
	GameEndTime   []string  `json:"GameEndTime"`
	ChannelID     []int     `json:"ChannelID"`
	LineCode      []string  `json:"LineCode"`
}

func at[T any](s []T, i int) T {
	var zero T
	if i < len(s) {
		return s[i]
	}
	return zero
}

func parseRecordList(raw json.RawMessage) ([]Record, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	// the documented columnar object: {"GameID":[...],"Accounts":[...],...}
	var cols recordListColumns
	if err := json.Unmarshal(raw, &cols); err == nil && (len(cols.GameID) > 0 || len(cols.Accounts) > 0) {
		n := max(len(cols.GameID), len(cols.Accounts))
		// ponytail: the vendor is documented to send aligned columns; if it ever ships a shorter CellScore / AllBet array, rows past
		// that length read as 0 (Go's zero value) instead of failing. Logged, so a "confirm 0" run can be told from a genuine 0.
		if len(cols.CellScore) < n || len(cols.AllBet) < n {
			logx.Infof("v8poker: S6 columnar array length mismatch n=%d CellScore=%d AllBet=%d, short rows will read as 0", n, len(cols.CellScore), len(cols.AllBet))
		}
		out := make([]Record, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, Record{
				GameID: at(cols.GameID, i), Accounts: at(cols.Accounts, i), ServerID: at(cols.ServerID, i), KindID: at(cols.KindID, i),
				TableID: at(cols.TableID, i), ChairID: at(cols.ChairID, i), UserCount: at(cols.UserCount, i), CellScore: at(cols.CellScore, i),
				AllBet: at(cols.AllBet, i), Profit: at(cols.Profit, i), Revenue: at(cols.Revenue, i), GameStartTime: at(cols.GameStartTime, i),
				GameEndTime: at(cols.GameEndTime, i), ChannelID: at(cols.ChannelID, i), LineCode: at(cols.LineCode, i),
			})
		}
		return out, nil
	}
	// fallback: an array of row objects (some environments and older docs)
	var rows []Record
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("unexpected list shape: %w", err)
	}
	return rows, nil
}

// ---- Fetcher --------------------------------------------------------------------------------------

// The orders the fetcher matches the slips against. *orders.Store implements it.
type FetchOrders interface {
	FirstByRoundID(ctx context.Context, username, roundID string) (*orders.Info, error)
	ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
	IntID(ctx context.Context, username, orderKey string) int64
}

// Fetcher pulls S6 getRecordHandle and stores the bet slips for the sweeper's confirm.
type Fetcher struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	state  *State
	q      *sweep.Queue
	orders FetchOrders
	tl     TickLock
	now    func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewFetcher(cfg *vendorcfg.Store, h call.HTTPDoer, st *State, q *sweep.Queue, o FetchOrders, tl TickLock) *Fetcher {
	return &Fetcher{cfg: cfg, http: h, state: st, q: q, orders: o, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start pulls once after a short delay, then every FetchInterval, until Stop; it blocks, as service.Service expects.
func (f *Fetcher) Start() {
	defer close(f.done)
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|v8poker] bet slip fetcher started, every %v", FetchInterval)
	select {
	case <-ctx.Done():
		return
	case <-time.After(firstFetchDelay):
		f.Tick(ctx)
	}
	t := time.NewTicker(FetchInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|v8poker] bet slip fetcher stopped")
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

// Tick runs one pull (exported for tests). Only one instance of the cluster gets the tick lock (the legacy lock name).
func (f *Fetcher) Tick(ctx context.Context) {
	unlock, ok := f.tl.TryLock(ctx, "rs:gc:sweep:v8poker:fetch", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	f.fetch(ctx)
}

func (f *Fetcher) fetch(ctx context.Context) {
	cfg, err := vendorcfg.Load[Config](ctx, f.cfg, Code)
	if err != nil || cfg.RecordAPIURL == "" {
		return
	}
	cursor, err := f.state.Cursor(ctx)
	if err != nil {
		logx.Errorf("[sweep|v8poker] reading the record cursor failed: %v", err)
		return
	}
	if cursor == 0 {
		cursor = f.now().Unix() - recordLagSeconds - recordWindowSeconds
	}
	records, newCursor, err := f.records(ctx, cfg, cursor)
	if err != nil {
		logx.Errorf("[sweep|v8poker] S6 pull failed, the cursor stays: %v", err)
		return
	}

	stored := 0
	for _, rec := range records {
		if rec.GameID == "" {
			continue
		}
		player := NormalizeAccount(rec.Accounts, cfg.Agent)
		kindID := strconv.Itoa(rec.KindID)
		if err := f.state.StoreRound(ctx, StoredRound{
			GameID: rec.GameID, PlayerID: player, KindID: kindID, CellScore: rec.CellScore, AllBet: rec.AllBet,
			Profit: rec.Profit, Revenue: rec.Revenue, GameEndAt: rec.GameEndTime,
		}); err != nil {
			logx.Infof("[sweep|v8poker|u=%s|k=%s] storing the slip failed game_id=%s: %v", player, rec.GameID, rec.GameID, err)
			continue
		}
		stored++
		if player != "" {
			f.reconcile(ctx, player, rec, kindID)
		}
	}
	if err := f.state.SetCursor(ctx, newCursor); err != nil {
		logx.Errorf("[sweep|v8poker] saving the record cursor failed: %v", err)
	}
	if stored > 0 || newCursor != cursor {
		logx.Infof("[sweep|v8poker] S6 pull done: records=%d stored=%d cursor=%d->%d", len(records), stored, cursor, newCursor)
	}
}

// reconcile matches a slip with the local bet of its game. A settled bet is queued for the valid-bet confirm here, whether or not the
// callback's own best-effort queueing worked (the queue keeps a member's first enqueue time, so this is harmless).
func (f *Fetcher) reconcile(ctx context.Context, player string, rec Record, kindID string) {
	bet, _ := f.orders.FirstByRoundID(ctx, player, rec.GameID)
	if bet == nil {
		logx.Infof("[sweep|v8poker|u=%s|k=%s] no local order for the slip game_id=%s player=%s allbet=%.2f", player, rec.GameID, rec.GameID, player, rec.AllBet)
		return
	}
	settle, _ := f.orders.ByTransID(ctx, player, "return_"+bet.OrderID)
	if settle == nil {
		settle, _ = f.orders.ByTransID(ctx, player, "return_"+bet.TransId)
	}
	if settle == nil {
		logx.Infof("[sweep|v8poker|u=%s|k=%s] slip matches a bet not settled yet game_id=%s order=%s cell=%.2f allbet=%.2f", player, bet.OrderID, rec.GameID, bet.OrderID, rec.CellScore, rec.AllBet)
		return
	}
	logx.Infof("[sweep|v8poker|u=%s|k=%s] slip matches a settle game_id=%s order=%s cell=%.2f allbet=%.2f profit=%.2f local_payout=%.2f",
		player, bet.OrderID, rec.GameID, bet.OrderID, rec.CellScore, rec.AllBet, rec.Profit, money.ToYuan(settle.Amount))
	// transferNo mirrors the callback's own derivation, so the queue member is what the sweeper expects
	transferNo := bet.TransId
	if transferNo == "" {
		transferNo = bet.OrderID
	}
	if f.orders.IntID(ctx, player, transferNo) > 0 {
		_ = f.state.StoreMeta(ctx, OrderMeta{PlayerID: player, OrderID: transferNo, RoundNo: rec.GameID, KindID: kindID})
		if err := f.q.Enqueue(ctx, player, transferNo); err != nil {
			logx.Infof("[sweep|v8poker|u=%s|k=%s] queueing the order for its valid bet failed order=%s: %v", player, transferNo, transferNo, err)
		}
	}
}

// records pulls S6 getRecordHandle for the window after the cursor and returns the slips with the cursor to continue from.
func (f *Fetcher) records(ctx context.Context, cfg Config, from int64) ([]Record, int64, error) {
	if cfg.RecordAPIURL == "" {
		return nil, from, errors.New("v8poker: record_api_url not configured")
	}
	if cfg.Agent == "" || cfg.MD5Key == "" || cfg.DESKey == "" {
		return nil, from, errors.New("v8poker: agent / md5_key / des_key not configured")
	}
	now := f.now()
	endCap := now.Unix() - recordLagSeconds
	startSec := from
	if startSec <= 0 {
		startSec = endCap - recordWindowSeconds
	}
	if from > 0 {
		startSec = from - recordOverlapSeconds
	}
	endSec := min(startSec+recordWindowSeconds, endCap)
	if startSec >= endSec {
		return nil, from, nil
	}

	// the doc: the param plaintext is s=6&startTime=<ms>&endTime=<ms>, Unix milliseconds
	plain := fmt.Sprintf("s=6&startTime=%d&endTime=%d", startSec*1000, endSec*1000)
	paramEnc, err := EncryptParam(plain, cfg.DESKey)
	if err != nil {
		return nil, from, fmt.Errorf("v8poker: encrypt S6 param: %w", err)
	}
	timestamp := strconv.FormatInt(now.UnixMilli(), 10)
	apiURL := strings.TrimRight(cfg.RecordAPIURL, "/") + "?" + url.Values{
		"agent": {cfg.Agent}, "timestamp": {timestamp}, "param": {paramEnc}, "key": {BuildKey(cfg.Agent, timestamp, cfg.MD5Key)},
	}.Encode()

	window := fmt.Sprintf("cst=[%s,%s]", time.Unix(startSec, 0).In(cstZone).Format("2006-01-02 15:04:05"), time.Unix(endSec, 0).In(cstZone).Format("2006-01-02 15:04:05"))
	logx.WithContext(ctx).Infof("v8poker: S6 pull plain=%s %s", plain, window)
	status, raw, err := call.Do(ctx, f.http, "GET", apiURL, nil, nil)
	if err != nil {
		return nil, from, fmt.Errorf("v8poker: S6 request failed: %w", err)
	}
	if status < 200 || status > 299 {
		return nil, from, fmt.Errorf("v8poker: S6 request failed: http status %d", status)
	}
	var resp recordHandleResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, from, fmt.Errorf("v8poker: parse S6 response: %w body=%s", err, raw)
	}
	switch resp.D.Code {
	case 0:
	case errNoRecord:
		logx.WithContext(ctx).Infof("v8poker: S6 no records in the window (code=%d), the cursor moves on", resp.D.Code)
		return nil, endSec, nil
	case errTimeRangeExceeded:
		logx.WithContext(ctx).Errorf("v8poker: S6 window expired, data lost for %s (code=%d), the cursor moves on", window, resp.D.Code)
		return nil, endSec, nil
	case errTooFrequent:
		return nil, from, fmt.Errorf("v8poker: S6 too frequent (code=%d)", resp.D.Code)
	default:
		return nil, from, fmt.Errorf("v8poker: S6 vendor code=%d body=%s", resp.D.Code, raw)
	}
	list, err := parseRecordList(resp.D.List)
	if err != nil {
		return nil, from, fmt.Errorf("v8poker: parse S6 list: %w body=%s", err, raw)
	}
	return list, endSec, nil
}

// ---- Sweeper --------------------------------------------------------------------------------------

// The sockets of the sweeper. *walletflow.Flow implements Settler.
type Settler interface {
	WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
	ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
}

var _ Settler = (*walletflow.Flow)(nil)

// Sweeper confirms the valid bet (CellScore) of queued orders from their stored slips.
type Sweeper struct {
	state *State
	q     *sweep.Queue
	w     Settler
	tl    TickLock
	now   func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewSweeper(st *State, q *sweep.Queue, w Settler, tl TickLock) *Sweeper {
	return &Sweeper{state: st, q: q, w: w, tl: tl, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *Sweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|v8poker] valid bet sweeper started, every %v", SweepInterval)
	t := time.NewTicker(SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|v8poker] valid bet sweeper stopped")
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
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:v8poker:vb", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	s.enrich(ctx)
	s.dropStale(ctx)
}

func (s *Sweeper) enrich(ctx context.Context) {
	bets, err := s.q.Stale(ctx, math.MaxInt64, scanBatch) // every queued order
	if err != nil {
		logx.Errorf("[sweep|v8poker] scanning the valid-bet queue failed: %v", err)
		return
	}
	for _, bet := range bets {
		meta, ok, err := s.state.Meta(ctx, bet.BetNo)
		if err != nil {
			logx.Infof("[sweep|v8poker|u=%s|k=%s] reading the order meta failed order=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, err)
			continue
		}
		roundNo, kindID := "", ""
		if ok && meta != nil {
			roundNo, kindID = meta.RoundNo, meta.KindID
		}
		if roundNo == "" {
			roundNo = bet.BetNo
		}
		round, ok, err := s.state.Round(ctx, roundNo)
		if err != nil {
			logx.Infof("[sweep|v8poker|u=%s|k=%s] reading the stored slip failed game_id=%s: %v", bet.PlayerID, bet.BetNo, roundNo, err)
			continue
		}
		if !ok {
			// no S6 slip for this key yet. Usually transient (the fetcher lags the settle by about 5 minutes); a miss that lasts means
			// the gameNo (meta.RoundNo) is not the S6 GameID, or the fetcher is not storing.
			logx.Infof("[sweep|v8poker|u=%s|k=%s] no S6 slip yet, skipped round_key=%s (meta_ok=%v)", bet.PlayerID, bet.BetNo, roundNo, meta != nil)
			continue
		}
		if kindID == "" {
			kindID = round.KindID
		}
		if kindID == "" {
			logx.Infof("[sweep|v8poker|u=%s|k=%s] no KindID, skipped order=%s game_id=%s", bet.PlayerID, bet.BetNo, bet.BetNo, roundNo)
			continue
		}
		var cvErr error
		lockErr := s.w.WithUser(ctx, walletflow.ParseUsername(bet.PlayerID), func(ctx context.Context) error {
			cvErr = s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: bet.PlayerID, GameKey: kindID, OrderKey: bet.BetNo, Valid: round.CellScore})
			return nil
		})
		if lockErr != nil {
			logx.Infof("[sweep|v8poker|u=%s|k=%s] could not get the player lock, skipped: %v", bet.PlayerID, bet.BetNo, lockErr)
			continue
		}
		if cvErr != nil {
			logx.Errorf("[sweep|v8poker|u=%s|k=%s] confirming the valid bet failed, retried next tick: order=%s game_id=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, roundNo, cvErr)
			continue
		}
		if err := s.q.Dequeue(ctx, bet.PlayerID, bet.BetNo); err != nil {
			logx.Errorf("[sweep|v8poker|u=%s|k=%s] dequeue failed: %v", bet.PlayerID, bet.BetNo, err)
		}
		logx.Infof("[sweep|v8poker|u=%s|k=%s] valid bet confirmed: order=%s game_id=%s valid=%.2f allbet=%.2f", bet.PlayerID, bet.BetNo, bet.BetNo, roundNo, round.CellScore, round.AllBet)
	}
}

// dropStale gives up on orders whose slip never showed up within 24 hours.
func (s *Sweeper) dropStale(ctx context.Context) {
	stale, err := s.q.Stale(ctx, s.now().Add(-maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|v8poker] scanning for stale orders failed: %v", err)
		return
	}
	for _, pb := range stale {
		logx.Errorf("[sweep|v8poker|u=%s|k=%s] valid bet confirmation timed out, dropped: order=%s queued %s", pb.PlayerID, pb.BetNo, pb.BetNo, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
		if err := s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo); err != nil {
			logx.Errorf("[sweep|v8poker|u=%s|k=%s] dropping the order failed: %v", pb.PlayerID, pb.BetNo, err)
		}
	}
}
