package wc

import (
	"context"
	"encoding/json"
	"errors"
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
	"oa.98ent.com/p9/game-connector/pkg/util/validbet"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// WHITECLIFF's settle and valid-bet reports come from one place, getRawData, which only the Fetcher calls. It stores each settled bet
// locally (by its transaction id); two consumers read that store, as in the legacy gateway:
//
//   - the settle sweeper (a sweep.Runner over SettleSource) settles the bets the Debit callback queued as open (wallet:wc:settle:pending)
//     once the report shows them resolved, in case the Credit callback never came;
//   - the VBSweeper confirms the valid bet of the bets queued for it (wallet:wc:vb_pending): live-product (prd 1) bets, and every bet
//     the settle sweeper settled. A valid bet of 0 may only be the report not having the result yet, so it is believed only after a minute.
const (
	FetchInterval = 15 * time.Second // 4 calls a minute per product, well under the limit of 10
	SettleTick    = 30 * time.Second
	VBTick        = 5 * time.Second
	maxAge        = 24 * time.Hour
	scanBatch     = 500
	tickExpiry    = 3 * time.Minute
	overlapSec    = int64(2)
	// zeroValidWait is how long a valid bet of 0 waits for the report's final result before 0 is taken as the answer.
	zeroValidWait = 60 * time.Second

	// scale is the cents the stored bet data is kept in (the legacy WcScale).
	scale = 100

	// Currency is the fallback when the player's wallet currency is unknown.
	Currency = "CNY"

	// Legacy Redis keys. The settle sweeper's queue has a cursor key of its own: the real cursor (wallet:wc:settle:cursor) is the
	// Fetcher's, so the runner must not write it.
	SettlePendingKey    = "wallet:wc:settle:pending"
	SettleRunnerKey     = "wallet:wc:settle:runner_cursor"
	ValidPendingKey     = "wallet:wc:vb_pending"
	ValidCursorKey      = "wallet:wc:vb_cursor"
	storedBetPrefix     = "wallet:wc:betdata:"
	storedBetTTLSeconds = 48 * 60 * 60

	statusWon    = 1
	statusLost   = 2
	statusRefund = 3
)

// IsLiveProduct is the Evolution live product, the only one whose valid bet comes from the report.
func IsLiveProduct(prdID int) bool { return prdID == 1 }

// Queues are the three queues of WHITECLIFF: Settle is the runner's view of the pending bets, Fetch the same pending bets with the real
// cursor, Valid the valid-bet queue.
type Queues struct{ Settle, Fetch, Valid *sweep.Queue }

func NewQueues(rds *redis.Redis) Queues {
	return Queues{
		Settle: sweep.NewQueueKeys(rds, SettlePendingKey, SettleRunnerKey),
		Fetch:  sweep.NewQueue(rds, "wc"), // wallet:wc:settle:pending and wallet:wc:settle:cursor
		Valid:  sweep.NewQueueKeys(rds, ValidPendingKey, ValidCursorKey),
	}
}

// StoredBet is one bet record fetched from the vendor and stored locally.
type StoredBet struct {
	PlayerID       string `json:"player_id"`
	RoundNo        string `json:"round_no"`
	BetAmount      int64  `json:"bet_amount"`       // cents
	WinAmount      int64  `json:"win_amount"`       // cents, the gross payout; 0 for a loss
	ValidBetAmount int64  `json:"valid_bet_amount"` // cents; 0 for a tie or refund
	Status         int    `json:"status"`
	GameTypeID     string `json:"game_type_id"` // the prd_id as text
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

// IntIDs resolves the wallet order id of a bet (0 when unknown). *orders.Store implements it.
type IntIDs interface {
	IntID(ctx context.Context, username, orderKey string) int64
}

// TickLock is the cluster lock of a tick. *lock.Locker implements it.
type TickLock interface {
	TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
}

// BetOrders finds and records the orders the callbacks left.
type BetOrders interface {
	ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
	Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
}

// gameKey is the game the wallet knows the bet by: the stored data has the prd_id only, while the debit used "prd_id-game_id", which
// the debit order recorded as its game id.
func gameKey(ctx context.Context, o BetOrders, player, betNo, fallback string) string {
	if debit, err := o.ByTransID(ctx, player, betNo); err == nil && debit != nil && debit.GameID != "" {
		return debit.GameID
	}
	return fallback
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

func (s *SettleSource) Name() string    { return "wc" }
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
			logx.WithContext(ctx).Infof("[sweep|wc|u=%s|k=%s] reading the stored bet failed bet_no=%s: %v", pb.PlayerID, pb.BetNo, pb.BetNo, err)
			continue
		}
		if !ok {
			continue // the Fetcher has not written this bet yet: next tick
		}
		gk := gameKey(ctx, s.orders, stored.PlayerID, pb.BetNo, stored.GameTypeID)
		bet := float64(stored.BetAmount) / scale
		var credit float64
		outcome := sweep.Lost
		switch stored.Status {
		case statusWon:
			credit, outcome = float64(stored.WinAmount)/scale, sweep.Won
		case statusRefund:
			credit, outcome = bet, sweep.Refund
		}
		item := sweep.Item{BetNo: pb.BetNo, Outcome: outcome, Bet: bet, Credit: credit, After: s.after(stored.PlayerID, stored.RoundNo, gk, credit, outcome)}
		key := stored.PlayerID + "|" + stored.RoundNo + "|" + gk
		if i, ok := byKey[key]; ok {
			rounds[i].Items = append(rounds[i].Items, item)
			continue
		}
		byKey[key] = len(rounds)
		rounds = append(rounds, sweep.Round{PlayerID: stored.PlayerID, RoundNo: stored.RoundNo, GameKey: gk, Items: []sweep.Item{item}})
	}
	return rounds, cursor, nil
}

// after is what the legacy sweeper did once a bet was settled: queue it for its valid bet, and record the settle under "credit_<bet>"
// so a Credit callback that comes late is a repeat.
func (s *SettleSource) after(player, round, gk string, credit float64, outcome sweep.Outcome) func(context.Context, sweep.Item, *walletflow.Balance) {
	return func(ctx context.Context, it sweep.Item, bal *walletflow.Balance) {
		// valid bet enrichment goes through the queue (and its retries) rather than an inline call
		if err := s.vq.Enqueue(ctx, player, it.BetNo); err != nil {
			logx.WithContext(ctx).Infof("[sweep|wc|u=%s|k=%s] queueing the valid bet failed (ignored): bet_no=%s: %v", player, it.BetNo, it.BetNo, err)
		}
		status := 2
		switch outcome {
		case sweep.Won:
			status = 3
		case sweep.Lost:
			status = 4
		}
		var prior int64
		if debit, _ := s.orders.ByTransID(ctx, player, it.BetNo); debit != nil {
			prior = debit.BalanceNew
		}
		s.orders.Save(ctx, &orders.Info{
			TransId: "credit_" + it.BetNo, OrderID: it.BetNo, RoundID: round, UserID: player, Amount: money.ToMinor(credit),
			TransType: "settle", GameKey: gk, Balance: prior, BalanceNew: bal.Minor, CreateTime: s.now(), Status: status,
			IntTransId: s.newID(), WalletLogId: strconv.FormatInt(bal.OrderID, 10),
		}, nil, nil, "")
	}
}

// ---- Fetcher --------------------------------------------------------------------------------------

type rawDataReq struct {
	PrdID     int    `json:"prd_id"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	IsSettle  int    `json:"is_settle"` // 1 = filter by credit (settlement) time
}

type rawBet struct {
	Code          string  `json:"code"`
	Stake         float64 `json:"stake"`
	Payout        float64 `json:"payout"`
	TransactionID string  `json:"transactionId"`
}

type rawParticipant struct {
	PlayerID string   `json:"playerId"`
	Bets     []rawBet `json:"bets"`
}

type rawGame struct {
	ID           string           `json:"id"`
	Status       string           `json:"status"` // "Resolved" = settled
	GameType     string           `json:"gameType"`
	Participants []rawParticipant `json:"participants"`
}

type rawDataResp struct {
	Status  int    `json:"status"`
	Error   string `json:"error"`
	RawData []struct {
		Data rawGame `json:"data"`
	} `json:"raw_data"`
}

// fetchedItem is a settled bet of the report, before it is stored.
type fetchedItem struct {
	betNo      string
	betAmount  int64
	winAmount  int64
	validBet   int64
	status     int
	gameTypeID string
}

type fetchedRound struct {
	player, round string
	items         []fetchedItem
}

// Fetcher polls getRawData and stores the settled bets. It is the only component that calls the vendor.
type Fetcher struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	users  *Users
	store  *Store
	q      Queues
	orders IntIDs
	tl     TickLock
	now    func() time.Time
	sleep  func(d time.Duration)

	cancel context.CancelFunc
	done   chan struct{}
}

func NewFetcher(cfg *vendorcfg.Store, h call.HTTPDoer, users *Users, st *Store, q Queues, o IntIDs, tl TickLock) *Fetcher {
	return &Fetcher{cfg: cfg, http: h, users: users, store: st, q: q, orders: o, tl: tl, now: time.Now, sleep: time.Sleep, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (f *Fetcher) Start() {
	defer close(f.done)
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|wc] bet data fetcher started, every %v", FetchInterval)
	t := time.NewTicker(FetchInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|wc] bet data fetcher stopped")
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
	unlock, ok := f.tl.TryLock(ctx, "rs:gc:sweep:wc:fetch", tickExpiry)
	if !ok {
		return
	}
	defer unlock()
	f.fetch(ctx)
}

func (f *Fetcher) fetch(ctx context.Context) {
	// ponytail: prd_id 1 is the only valid WC product on this integration; no config needed
	prdIDs := []int{1}
	cursor, err := f.q.Fetch.Cursor(ctx)
	if err != nil {
		logx.Errorf("[sweep|wc] reading the cursor failed: %v", err)
		return
	}
	if cursor == 0 {
		cursor = f.bootstrap(ctx)
	}
	rounds, newCursor, err := f.settledRounds(ctx, cursor, prdIDs)
	if err != nil {
		logx.Errorf("[sweep|wc] fetching the settled bets failed, the cursor stays: %v", err)
		return
	}
	stored := 0
	for _, r := range rounds {
		for _, it := range r.items {
			if err := f.store.Put(ctx, it.betNo, StoredBet{
				PlayerID: r.player, RoundNo: r.round, BetAmount: it.betAmount, WinAmount: it.winAmount,
				ValidBetAmount: it.validBet, Status: it.status, GameTypeID: it.gameTypeID,
			}); err != nil {
				logx.Infof("[sweep|wc|u=%s|k=%s] storing the bet failed bet_no=%s: %v", r.player, it.betNo, it.betNo, err)
				continue
			}
			stored++
			// self-heal: this settled bet is queued for its valid bet whether or not the callback's own enqueue worked (the queue keeps a
			// member's first enqueue time). Only if the order id resolves, so a bet the sweeper could never confirm is not queued.
			if f.orders.IntID(ctx, r.player, it.betNo) > 0 {
				if err := f.q.Valid.Enqueue(ctx, r.player, it.betNo); err != nil {
					logx.Infof("[sweep|wc|u=%s|k=%s] self-heal queueing of the valid bet failed bet_no=%s: %v", r.player, it.betNo, it.betNo, err)
				}
			}
		}
	}
	save := max(newCursor-overlapSec, cursor)
	if err := f.q.Fetch.SetCursor(ctx, save); err != nil {
		logx.Errorf("[sweep|wc] saving the cursor failed: %v", err)
	}
	if stored > 0 {
		logx.Infof("[sweep|wc] bet data stored: rounds=%d bets=%d cursor=%d->%d", len(rounds), stored, cursor, save)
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

// settledRounds asks getRawData for the bets settled in a 30 minute window from the cursor, for each product. Rate limit: 10 calls a
// minute; the calls of several products are spaced.
func (f *Fetcher) settledRounds(ctx context.Context, from int64, prdIDs []int) ([]fetchedRound, int64, error) {
	cfg, err := vendorcfg.Load[Config](ctx, f.cfg, Code)
	if err != nil {
		return nil, from, err
	}
	startSec := from - overlapSec
	endSec := startSec + 30*60 // WC allows up to 2 hours
	if limit := f.now().Unix() - 10; endSec > limit {
		endSec = limit
	}
	if startSec >= endSec {
		return nil, from, nil
	}
	// WC takes timestamps as "YYYY-MM-DD HH:MM:SS" in UTC
	startStr := time.Unix(startSec, 0).UTC().Format("2006-01-02 15:04:05")
	endStr := time.Unix(endSec, 0).UTC().Format("2006-01-02 15:04:05")

	byKey := map[string]int{}
	var rounds []fetchedRound
	for i, prdID := range prdIDs {
		if i > 0 {
			f.sleep(7 * time.Second)
		}
		body, err := json.Marshal(rawDataReq{PrdID: prdID, StartDate: startStr, EndDate: endStr, IsSettle: 1})
		if err != nil {
			return nil, from, err
		}
		status, raw, err := call.PostJSON(ctx, f.http, strings.TrimRight(cfg.BaseAPIURL, "/")+"/getRawData", body,
			map[string]string{"ag-code": cfg.IntegratorCode, "ag-token": cfg.IntegratorToken})
		if err != nil {
			return nil, from, fmt.Errorf("getRawData request failed prd_id=%d: %v", prdID, err)
		}
		if status < 200 || status > 299 {
			return nil, from, fmt.Errorf("getRawData request failed prd_id=%d: http status %d", prdID, status)
		}
		var resp rawDataResp
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, from, fmt.Errorf("parsing the response failed prd_id=%d: %v", prdID, err)
		}
		if resp.Status != 1 {
			// "cache bet detail not found!" is no records in this window: the cursor moves on as usual
			if resp.Error == "cache bet detail not found!" {
				continue
			}
			return nil, from, fmt.Errorf("vendor error prd_id=%d status=%d err=%s", prdID, resp.Status, resp.Error)
		}
		prdStr := strconv.Itoa(prdID)
		for _, item := range resp.RawData {
			d := item.Data
			if d.Status != "Resolved" {
				continue
			}
			for _, p := range d.Participants {
				if p.PlayerID == "" {
					continue
				}
				uid, _ := strconv.ParseInt(p.PlayerID, 10, 64)
				login := f.users.LoginName(ctx, uid)
				key := login + "|" + d.ID
				if _, ok := byKey[key]; !ok {
					byKey[key] = len(rounds)
					rounds = append(rounds, fetchedRound{player: login, round: d.ID})
				}
				idx := byKey[key]

				// WC sends several bet legs per transactionId (DT_Dragon + DT_Tiger, say): they are added into one item per transaction,
				// to match the single Debit / Credit pair
				type txnAgg struct {
					totalStake, totalPayout float64
					legs                    []validbet.BetItem
				}
				txns := map[string]*txnAgg{}
				var order []string
				for _, bet := range p.Bets {
					if bet.TransactionID == "" {
						continue
					}
					agg, ok := txns[bet.TransactionID]
					if !ok {
						agg = &txnAgg{}
						txns[bet.TransactionID] = agg
						order = append(order, bet.TransactionID)
					}
					agg.totalStake += bet.Stake
					agg.totalPayout += bet.Payout
					// _Fee bets are house fees: out of the hedge computation
					if !strings.HasSuffix(bet.Code, "_Fee") {
						if label, ok := codeToCanonical(bet.Code); ok {
							agg.legs = append(agg.legs, validbet.BetItem{Option: label, Amount: bet.Stake})
						}
					}
				}
				for _, txnID := range order {
					agg := txns[txnID]
					var status int
					switch {
					case agg.totalPayout == 0:
						status = statusLost
					case agg.totalPayout >= agg.totalStake:
						status = statusWon
					default:
						// a partial payout (split win and loss legs that net to a loss)
						status = statusLost
					}
					vb := validbet.GetValidBet(validbet.BetDetail{VendorCode: Code, BetID: txnID, Legs: agg.legs})
					rounds[idx].items = append(rounds[idx].items, fetchedItem{
						betNo: txnID, betAmount: int64(agg.totalStake * scale), winAmount: int64(agg.totalPayout * scale),
						validBet: int64(vb * scale), status: status, gameTypeID: prdStr,
					})
				}
			}
		}
	}
	return rounds, endSec, nil
}

// codeToCanonical maps a WC bet code to the canonical label of the validbet hedge table. (_, false) for the codes that are left out of
// the valid bet (fees, lightning charges).
func codeToCanonical(code string) (string, bool) {
	// _Lightning bets are feature-access charges (always payout 0): treated like fees
	if strings.HasSuffix(code, "_Lightning") {
		return "", false
	}
	switch code {
	// Dragon Tiger
	case "DT_Dragon":
		return "龙", true
	case "DT_Tiger":
		return "虎", true
	case "DT_Tie":
		return "和", true
	// Baccarat
	case "BAC_Banker":
		return "庄", true
	case "BAC_Player":
		return "闲", true
	case "BAC_Tie":
		return "和", true
	case "BAC_BankerPair", "BAC_PlayerPair":
		return code, true // side bets: not a hedge, counted in full
	// Sic Bo
	case "SicBo_Big":
		return "大", true
	case "SicBo_Small":
		return "小", true
	// Roulette even-money and range bets
	case "ROU_Red":
		return "红", true
	case "ROU_Black":
		return "黑", true
	case "ROU_Odd":
		return "单", true
	case "ROU_Even":
		return "双", true
	case "ROU_118":
		return "小", true
	case "ROU_1936":
		return "大", true
	default:
		return code, true // unknown: counted in full rather than dropped
	}
}

// ---- valid bet sweeper ----------------------------------------------------------------------------

// The sockets of the VBSweeper. *walletflow.Flow implements Settler.
type Settler interface {
	WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
	ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
}

var _ Settler = (*walletflow.Flow)(nil)

// VBSweeper confirms the valid bet of the queued bets from their stored data.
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
	logx.Infof("[sweep|wc] valid bet sweeper started, every %v", VBTick)
	t := time.NewTicker(VBTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|wc] valid bet sweeper stopped")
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
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:wc:vb", tickExpiry)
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
		logx.Errorf("[sweep|wc] scanning the valid-bet queue failed: %v", err)
		return
	}
	for _, bet := range bets {
		stored, ok, err := s.store.Get(ctx, bet.BetNo)
		if err != nil {
			logx.Infof("[sweep|wc|u=%s|k=%s] reading the stored bet failed bet_no=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, err)
			continue
		}
		if !ok {
			continue // the Fetcher has not written it yet: next tick
		}
		// the valid bet may still be 0 because the Fetcher has not seen the final result: a minute is waited before 0 is believed
		// (a tie or refund)
		if stored.ValidBetAmount == 0 {
			if s.now().UnixMilli()-bet.EnqueuedAtMs < zeroValidWait.Milliseconds() {
				continue
			}
			logx.Infof("[sweep|wc|u=%s|k=%s] valid bet of 0 waited long enough, confirmed as 0: bet_no=%s", bet.PlayerID, bet.BetNo, bet.BetNo)
		}
		var cvErr error
		lockErr := s.w.WithUser(ctx, walletflow.ParseUsername(bet.PlayerID), func(ctx context.Context) error {
			gk := gameKey(ctx, s.orders, bet.PlayerID, bet.BetNo, stored.GameTypeID)
			cvErr = s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: bet.PlayerID, GameKey: gk, OrderKey: bet.BetNo, Valid: float64(stored.ValidBetAmount) / scale})
			return nil
		})
		if lockErr != nil {
			logx.Infof("[sweep|wc|u=%s|k=%s] could not get the player lock, skipped: %v", bet.PlayerID, bet.BetNo, lockErr)
			continue
		}
		if cvErr != nil {
			logx.Errorf("[sweep|wc|u=%s|k=%s] confirming the valid bet failed, retried next tick: bet_no=%s: %v", bet.PlayerID, bet.BetNo, bet.BetNo, cvErr)
			continue
		}
		if err := s.q.Dequeue(ctx, bet.PlayerID, bet.BetNo); err != nil {
			logx.Errorf("[sweep|wc|u=%s|k=%s] dequeue failed: %v", bet.PlayerID, bet.BetNo, err)
		}
		logx.Infof("[sweep|wc|u=%s|k=%s] valid bet confirmed: round=%s bet_no=%s valid_bet=%.2f", bet.PlayerID, bet.BetNo, stored.RoundNo, bet.BetNo, float64(stored.ValidBetAmount)/scale)
	}
}

// dropStale gives up on bets whose valid bet never came within 24 hours.
func (s *VBSweeper) dropStale(ctx context.Context) {
	stale, err := s.q.Stale(ctx, s.now().Add(-maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|wc] scanning for stale valid-bet entries failed: %v", err)
		return
	}
	for _, pb := range stale {
		logx.Errorf("[sweep|wc|u=%s|k=%s] valid bet confirmation waited past the maximum age, dropped: bet_no=%s queued %s", pb.PlayerID, pb.BetNo, pb.BetNo, time.UnixMilli(pb.EnqueuedAtMs).Format(time.RFC3339))
		if err := s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo); err != nil {
			logx.Errorf("[sweep|wc|u=%s|k=%s] dropping the entry failed: %v", pb.PlayerID, pb.BetNo, err)
		}
	}
}
