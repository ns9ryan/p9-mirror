package relaxgaming

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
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

// A bet DCS never told us the result of is reconciled against DCS getBetData. A wager queues the bet (see Pending); endWager,
// cancelWager and cancelEndWager take it out again. What stays queued past staleAfter is stuck: the sweeper first looks at the
// order cache (the callback may have landed and only its confirm or dequeue got lost) and otherwise asks getBetData for the
// player's rows around the bet and settles or cancels it from what DCS says.
//
// There is no feed of settled rounds to read with a cursor (getBetData is per window, one call per 3 s), so this is not the
// generic sweep.Runner but a sweeper of its own, like dragongaming's.
const (
	SweepInterval = time.Minute
	// A bet normally settles within seconds; only bets older than this are stuck.
	staleAfter = 5 * time.Minute
	scanBatch  = 200
	// getBetData is limited to one call per 3s, so cap how many a tick may make.
	maxFetchesPerTick = 5
	tickExpiry        = 3 * time.Minute

	// getBetData window: <= 24h, starts just before the first bet of a group. A group only takes bets within groupSpan of
	// its first bet so each still has hours of data after it.
	windowLead = time.Minute
	windowLen  = 23*time.Hour + 30*time.Minute
	groupSpan  = 22 * time.Hour

	getBetDataPath = "/dcs/getBetData"
	// DCS 2.3: one request per 3 seconds, at most 5000 rows per page, window <= 24h.
	betDataMinGap   = 3 * time.Second
	betDataPageSize = 5000
	betDataTimeFmt  = "2006-01-02 15:04:05" // UTC
	providerCode    = "relax"

	// The TransId prefixes of the order records, shared with the callbacks.
	KindEnd    = "end"
	KindCancel = "cancel"

	// DCS wager_type values in getBetData rows (appendix 4.5), lower-cased for comparison.
	typeEndWager       = "endwager"
	typeCancelWager    = "cancelwager"
	typeCancelEndWager = "cancelendwager"
)

// The sockets of the sweeper. *walletflow.Flow, *orders.Store, *Pending and *lock.Locker implement them.
type (
	Settler interface {
		WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
		Settle(ctx context.Context, in walletflow.SettleIn) (*walletflow.Balance, error)
		ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
		Cancel(ctx context.Context, in walletflow.CancelIn) (*walletflow.Balance, error)
		Rollback(ctx context.Context, in walletflow.RollbackIn) (*walletflow.Balance, error)
	}
	Orders interface {
		ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
		LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
		Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
	}
	Bets interface {
		Get(ctx context.Context, playerID, wagerID string) (*PendingBet, error)
		Dequeue(ctx context.Context, playerID, wagerID string) error
		Stale(ctx context.Context, olderThanMs int64, limit int) ([]sweep.Pending, error)
	}
	TickLock interface {
		TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
	}
)

var (
	_ Settler = (*walletflow.Flow)(nil)
	_ Bets    = (*Pending)(nil)
)

type Sweeper struct {
	cfg  *vendorcfg.Store
	http call.HTTPDoer
	pend Bets
	w    Settler
	o    Orders
	tl   TickLock
	id   func() string
	now  func() time.Time
	gap  time.Duration // minimum spacing of getBetData calls

	gateMu sync.Mutex
	last   time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewSweeper(cfg *vendorcfg.Store, h call.HTTPDoer, pend Bets, w Settler, o Orders, tl TickLock, id func() string) *Sweeper {
	return &Sweeper{cfg: cfg, http: h, pend: pend, w: w, o: o, tl: tl, id: id, now: time.Now, gap: betDataMinGap, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *Sweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|relaxgaming] started, every %v", SweepInterval)
	t := time.NewTicker(SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|relaxgaming] stopped")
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

// stuckBet is a queued bet old enough to need attention, with its data.
type stuckBet struct {
	PendingBet
	enqueuedAt time.Time
}

// Tick runs one sweep (exported for tests). Only one instance of the cluster gets the tick lock.
func (s *Sweeper) Tick(ctx context.Context) {
	unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:"+QueueName+":settle", tickExpiry)
	if !ok {
		return
	}
	defer unlock()

	stale, err := s.pend.Stale(ctx, s.now().Add(-staleAfter).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|relaxgaming] scan pending queue failed: %v", err)
		return
	}
	var needResult []*stuckBet
	for _, pb := range stale {
		bet, err := s.pend.Get(ctx, pb.PlayerID, pb.BetNo)
		if err != nil {
			logx.Errorf("[sweep|relaxgaming|u=%s|k=%s] read pending bet failed: %v", pb.PlayerID, pb.BetNo, err)
			continue
		}
		if bet == nil {
			// The queue entry has lost its data; nothing can be settled from it.
			logx.Errorf("[sweep|relaxgaming|u=%s|k=%s] pending bet has no data, dropping", pb.PlayerID, pb.BetNo)
			_ = s.pend.Dequeue(ctx, pb.PlayerID, pb.BetNo)
			continue
		}
		sb := &stuckBet{PendingBet: *bet, enqueuedAt: time.UnixMilli(pb.EnqueuedAtMs)}
		if s.resolveLocally(ctx, sb) {
			continue
		}
		needResult = append(needResult, sb)
	}
	if len(needResult) > 0 {
		s.resolveFromDCS(ctx, needResult)
	}
}

// resolveLocally handles bets whose outcome is already known from the order cache, without calling DCS. It reports whether
// the bet is done and was dequeued.
func (s *Sweeper) resolveLocally(ctx context.Context, b *stuckBet) bool {
	latest, _ := s.o.LastByOrderID(ctx, b.PlayerID, b.WagerID)
	if latest == nil {
		return false
	}
	if latest.Status == orders.StatusCancelled {
		// Cancelled, but the dequeue was lost.
		_ = s.pend.Dequeue(ctx, b.PlayerID, b.WagerID)
		return true
	}
	if latest.Status == orders.StatusSettled {
		if end, _ := s.o.ByTransID(ctx, b.PlayerID, KindEnd+":"+b.WagerID); end != nil {
			// endWager settled this bet but ConfirmValid failed then; redo only the confirm.
			return s.reconfirm(ctx, b)
		}
	}
	return false
}

func (s *Sweeper) reconfirm(ctx context.Context, b *stuckBet) bool {
	done := false
	err := s.w.WithUser(ctx, walletflow.ParseUsername(b.PlayerID), func(ctx context.Context) error {
		if err := s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: b.PlayerID, GameKey: b.GameID, OrderKey: b.WagerID, Valid: b.Stake}); err != nil {
			logx.Errorf("[sweep|relaxgaming|u=%s|k=%s] ConfirmValid failed, retry next tick: %v", b.PlayerID, b.WagerID, err)
			return nil
		}
		if err := s.pend.Dequeue(ctx, b.PlayerID, b.WagerID); err != nil {
			logx.Errorf("[sweep|relaxgaming|u=%s|k=%s] dequeue failed: %v", b.PlayerID, b.WagerID, err)
			return nil
		}
		logx.Infof("[sweep|relaxgaming|u=%s|k=%s] re-confirmed valid bet=%.2f", b.PlayerID, b.WagerID, b.Stake)
		done = true
		return nil
	})
	if err != nil {
		logx.Infof("[sweep|relaxgaming|u=%s|k=%s] user lock failed, retry next tick: %v", b.PlayerID, b.WagerID, err)
		return false
	}
	return done
}

// ---- result from DCS --------------------------------------------------------------------------------

// betDataRow is one row of the DCS getBetData response (DCS 2.3). Only the fields the sweeper needs are decoded.
type betDataRow struct {
	BrandUID  string  `json:"brand_uid"`
	WagerType string  `json:"wager_type"`
	Amount    float64 `json:"amount"`
	RoundID   string  `json:"round_id"`
	WagerID   string  `json:"wager_id"`
}

type betDataResp struct {
	Code int          `json:"code"`
	Msg  string       `json:"msg"`
	Data []betDataRow `json:"data"`
	Page struct {
		CurrentPage int `json:"current_page"`
		TotalCount  int `json:"total_count"`
	} `json:"page"`
}

type betDataReq struct {
	BrandID   string `json:"brand_id"`
	Sign      string `json:"sign"`
	Page      int    `json:"page"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
	Currency  string `json:"currency"`
	Provider  string `json:"provider"`
	BrandUID  string `json:"brand_uid,omitempty"`
}

// signBetData implements DCS 2.3: UPPER(MD5(brand_id+start_time+end_time+api_key)).
func signBetData(brandID, start, end, apiKey string) string {
	sum := md5.Sum([]byte(brandID + start + end + apiKey))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// waitSlot spaces the getBetData calls at least gap apart.
func (s *Sweeper) waitSlot(ctx context.Context) error {
	s.gateMu.Lock()
	defer s.gateMu.Unlock()
	if wait := s.gap - s.now().Sub(s.last); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.last = s.now()
	return nil
}

// fetchBetData pulls every bet record of one player in [start, end] from DCS getBetData, following the pagination. The window
// must not exceed 24h (DCS rule).
func (s *Sweeper) fetchBetData(ctx context.Context, currency, brandUID string, start, end time.Time) ([]betDataRow, error) {
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, err
	}
	baseURL := cfg.BetDataURL
	if baseURL == "" {
		baseURL = cfg.ApiURL
	}
	if baseURL == "" || cfg.BrandID == "" || cfg.ApiKey == "" {
		return nil, errors.New("relaxgaming: bet_data_url/api_url, brand_id or api_key not configured")
	}
	if end.Sub(start) > 24*time.Hour {
		return nil, fmt.Errorf("relaxgaming: getBetData window %v exceeds 24h", end.Sub(start))
	}
	startStr, endStr := start.UTC().Format(betDataTimeFmt), end.UTC().Format(betDataTimeFmt)
	url := strings.TrimRight(baseURL, "/") + getBetDataPath

	var rows []betDataRow
	for page := 1; ; page++ {
		if err := s.waitSlot(ctx); err != nil {
			return nil, err
		}
		body, err := json.Marshal(betDataReq{
			BrandID: cfg.BrandID, Sign: signBetData(cfg.BrandID, startStr, endStr, cfg.ApiKey), Page: page,
			StartTime: startStr, EndTime: endStr, Currency: currency, Provider: providerCode, BrandUID: brandUID,
		})
		if err != nil {
			return nil, err
		}
		_, raw, err := call.PostJSON(ctx, s.http, url, body, nil)
		if err != nil {
			return nil, fmt.Errorf("relaxgaming: getBetData request failed: %w", err)
		}
		var resp betDataResp
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("relaxgaming: parse getBetData response failed: %w", err)
		}
		if resp.Code != codeSuccess {
			return nil, fmt.Errorf("relaxgaming: getBetData code=%d msg=%s", resp.Code, resp.Msg)
		}
		rows = append(rows, resp.Data...)
		if page*betDataPageSize >= resp.Page.TotalCount || len(resp.Data) == 0 {
			return rows, nil
		}
	}
}

// outcome is what DCS getBetData says happened to one wager.
type outcome struct {
	cancelled bool    // a cancelWager row exists: the stake was refunded
	ended     bool    // an endWager row exists
	reversed  bool    // every endWager was undone by a cancelEndWager
	payout    float64 // sum of endWager amounts
}

// classify reads the rows that belong to wagerID. Rows for other wagers are ignored.
func classify(rows []betDataRow, wagerID string) outcome {
	var o outcome
	var endN, cancelEndN int
	for _, r := range rows {
		if r.WagerID != wagerID {
			continue
		}
		switch strings.ToLower(r.WagerType) {
		case typeCancelWager:
			o.cancelled = true
		case typeEndWager:
			endN++
			o.payout += r.Amount
		case typeCancelEndWager:
			cancelEndN++
		}
	}
	o.ended = endN > 0
	o.reversed = cancelEndN > 0 && cancelEndN >= endN
	return o
}

// betGroup is a set of one player's stuck bets served by a single getBetData window.
type betGroup struct {
	playerID, currency string
	start, end         time.Time
	bets               []*stuckBet
}

// groupBets splits stuck bets into getBetData windows per player and currency. Bets are taken oldest first; a bet that is more
// than groupSpan after its group's first bet starts a new group.
func groupBets(bets []*stuckBet, now time.Time) []*betGroup {
	sorted := append([]*stuckBet(nil), bets...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].enqueuedAt.Before(sorted[j].enqueuedAt) })

	open := map[string]*betGroup{}
	var groups []*betGroup
	for _, b := range sorted {
		key := b.PlayerID + "|" + b.Currency
		g := open[key]
		if g == nil || b.enqueuedAt.Sub(g.bets[0].enqueuedAt) > groupSpan {
			start := b.enqueuedAt.Add(-windowLead)
			end := start.Add(windowLen)
			if end.After(now) {
				end = now
			}
			g = &betGroup{playerID: b.PlayerID, currency: b.Currency, start: start, end: end}
			open[key] = g
			groups = append(groups, g)
		}
		g.bets = append(g.bets, b)
	}
	return groups
}

func (s *Sweeper) resolveFromDCS(ctx context.Context, bets []*stuckBet) {
	groups := groupBets(bets, s.now())
	fetches, left := 0, 0
	for _, g := range groups {
		if fetches >= maxFetchesPerTick {
			left += len(g.bets)
			continue
		}
		fetches++
		rows, err := s.fetchBetData(ctx, g.currency, g.playerID, g.start, g.end)
		if err != nil {
			logx.Errorf("[sweep|relaxgaming|u=%s] getBetData failed (%s ~ %s), retry next tick: %v",
				g.playerID, g.start.UTC().Format(betDataTimeFmt), g.end.UTC().Format(betDataTimeFmt), err)
			continue
		}
		for _, b := range g.bets {
			s.apply(ctx, b, classify(rows, b.WagerID))
		}
	}
	if left > 0 {
		logx.Infof("[sweep|relaxgaming] %d stuck bets deferred to the next tick (getBetData limit)", left)
	}
}

func (s *Sweeper) apply(ctx context.Context, b *stuckBet, o outcome) {
	switch {
	case o.cancelled:
		s.cancelBet(ctx, b)
	case o.reversed:
		// DCS paid and then clawed the payout back: same end state as our cancelEndWager.
		logx.Infof("[sweep|relaxgaming|u=%s|k=%s] payout was reversed at DCS, dropping from queue", b.PlayerID, b.WagerID)
		_ = s.pend.Dequeue(ctx, b.PlayerID, b.WagerID)
	case o.ended:
		s.settle(ctx, b, o.payout)
	default:
		logx.Infof("[sweep|relaxgaming|u=%s|k=%s] no endWager at DCS yet, bet stays queued (enqueued %s)",
			b.PlayerID, b.WagerID, b.enqueuedAt.Format(time.RFC3339))
	}
}

// ---- settle / cancel (the same wallet calls as the callbacks) ---------------------------------------

// under runs fn holding the player's wallet lock. A lock that cannot be taken only postpones the bet to the next tick.
func (s *Sweeper) under(ctx context.Context, b *stuckBet, fn func(ctx context.Context)) {
	if err := s.w.WithUser(ctx, walletflow.ParseUsername(b.PlayerID), func(ctx context.Context) error {
		fn(ctx)
		return nil
	}); err != nil {
		logx.Infof("[sweep|relaxgaming|u=%s|k=%s] user lock failed, retry next tick: %v", b.PlayerID, b.WagerID, err)
	}
}

// settle books the DCS endWager payout on a stuck bet and confirms its valid amount. If a payout is already booked locally (an
// appendWager, say), it is kept: roll back, then settle again with the old payout plus the endWager amount, as the endWager
// callback does.
func (s *Sweeper) settle(ctx context.Context, b *stuckBet, endPayout float64) {
	s.under(ctx, b, func(ctx context.Context) {
		tag := "[sweep|relaxgaming|u=" + b.PlayerID + "|k=" + b.WagerID + "]"
		// The callback may have landed while we waited for the lock.
		if cur, _ := s.pend.Get(ctx, b.PlayerID, b.WagerID); cur == nil {
			return
		}
		latest, _ := s.o.LastByOrderID(ctx, b.PlayerID, b.WagerID)
		if latest != nil && latest.Status == orders.StatusCancelled {
			_ = s.pend.Dequeue(ctx, b.PlayerID, b.WagerID)
			return
		}
		if end, _ := s.o.ByTransID(ctx, b.PlayerID, KindEnd+":"+b.WagerID); end != nil && latest != nil && latest.Status == orders.StatusSettled {
			// endWager did arrive after all; only the confirm may be missing.
			s.confirmAndDequeue(ctx, b)
			return
		}

		prev := 0.0
		if latest != nil && latest.Status == orders.StatusSettled {
			prev = money.ToYuan(latest.Amount)
			if _, err := s.w.Rollback(ctx, walletflow.RollbackIn{
				VenCode: Code, Username: b.PlayerID, GameKey: b.GameID, OrderKey: b.WagerID, Currency: b.Currency, Amount: prev,
			}); err != nil && !errors.Is(err, wallet.ErrInvalidOrderStatus) {
				logx.Errorf("%s RollbackOrder failed, retry next tick: %v", tag, err)
				return
			}
		}
		cumulative := prev + endPayout
		bal, err := s.w.Settle(ctx, walletflow.SettleIn{
			VenCode: Code, Username: b.PlayerID, GameKey: b.GameID, OrderKey: b.WagerID, Currency: b.Currency, Payout: cumulative,
		})
		if err != nil {
			logx.Errorf("%s SettleOrder failed, retry next tick: %v", tag, err)
			return
		}

		// The same record the endWager callback writes, so a late DCS endWager is answered 5043.
		now := s.now()
		s.o.Save(ctx, &orders.Info{
			TransId: KindEnd + ":" + b.WagerID, OrderID: b.WagerID, UserID: b.PlayerID, RoundID: b.RoundID, GameID: b.GameID,
			Amount: money.ToMinor(cumulative), Currency: b.Currency, TransType: "settle", BalanceNew: bal.Minor, IntTransId: s.id(),
			WalletLogId: strconv.FormatInt(bal.OrderID, 10), Status: orders.StatusSettled, CreateTime: now, UpdateTime: now,
		}, nil, nil, "")

		logx.Infof("%s settled from DCS: bet=%.2f payout=%.2f balance=%.2f", tag, b.Stake, cumulative, bal.Yuan)
		s.confirmAndDequeue(ctx, b)
	})
}

// confirmAndDequeue assumes the caller holds the user lock.
func (s *Sweeper) confirmAndDequeue(ctx context.Context, b *stuckBet) {
	if err := s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: b.PlayerID, GameKey: b.GameID, OrderKey: b.WagerID, Valid: b.Stake}); err != nil {
		logx.Errorf("[sweep|relaxgaming|u=%s|k=%s] ConfirmValid failed, bet stays queued: %v", b.PlayerID, b.WagerID, err)
		return
	}
	if err := s.pend.Dequeue(ctx, b.PlayerID, b.WagerID); err != nil {
		logx.Errorf("[sweep|relaxgaming|u=%s|k=%s] dequeue failed: %v", b.PlayerID, b.WagerID, err)
	}
}

// cancelBet refunds a bet that DCS cancelled but whose cancelWager callback never reached us.
func (s *Sweeper) cancelBet(ctx context.Context, b *stuckBet) {
	s.under(ctx, b, func(ctx context.Context) {
		tag := "[sweep|relaxgaming|u=" + b.PlayerID + "|k=" + b.WagerID + "]"
		if cur, _ := s.pend.Get(ctx, b.PlayerID, b.WagerID); cur == nil {
			return
		}
		latest, _ := s.o.LastByOrderID(ctx, b.PlayerID, b.WagerID)
		if latest != nil && latest.Status == orders.StatusCancelled {
			_ = s.pend.Dequeue(ctx, b.PlayerID, b.WagerID)
			return
		}
		if latest != nil && latest.Status == orders.StatusSettled {
			if _, err := s.w.Rollback(ctx, walletflow.RollbackIn{
				VenCode: Code, Username: b.PlayerID, GameKey: b.GameID, OrderKey: b.WagerID, Currency: b.Currency, Amount: money.ToYuan(latest.Amount),
			}); err != nil && !errors.Is(err, wallet.ErrInvalidOrderStatus) {
				logx.Errorf("%s RollbackOrder failed, retry next tick: %v", tag, err)
				return
			}
		}
		bal, err := s.w.Cancel(ctx, walletflow.CancelIn{
			VenCode: Code, Username: b.PlayerID, GameKey: b.GameID, OrderKey: b.WagerID, Currency: b.Currency, Refund: b.Stake,
		})
		if err != nil {
			logx.Errorf("%s CancelOrder failed, retry next tick: %v", tag, err)
			return
		}
		if err := s.w.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: Code, Username: b.PlayerID, GameKey: b.GameID, OrderKey: b.WagerID, Valid: 0}); err != nil {
			logx.Infof("%s cancel ConfirmValid failed: %v", tag, err)
		}
		now := s.now()
		s.o.Save(ctx, &orders.Info{
			TransId: KindCancel + ":" + b.WagerID, OrderID: b.WagerID, UserID: b.PlayerID, RoundID: b.RoundID, GameID: b.GameID,
			Amount: money.ToMinor(b.Stake), Currency: b.Currency, TransType: "cancel", BalanceNew: bal.Minor, IntTransId: s.id(),
			WalletLogId: strconv.FormatInt(bal.OrderID, 10), Status: orders.StatusCancelled, CreateTime: now, UpdateTime: now,
		}, nil, nil, "")
		logx.Infof("%s cancelled from DCS: refund=%.2f balance=%.2f", tag, b.Stake, bal.Yuan)
		if err := s.pend.Dequeue(ctx, b.PlayerID, b.WagerID); err != nil {
			logx.Errorf("%s dequeue failed: %v", tag, err)
		}
	})
}
