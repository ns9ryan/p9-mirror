package wm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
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
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// WM's sweeper is push and pull together. Two queues of bet dealids, both fed by the callbacks:
//
//   - Settle: a bet was taken and WM has not yet sent the credit that settles its round. The pull below
//     (GetDateTimeReport) settles the round if WM never sends it.
//   - ValidBet: the round was settled by the callback, which carries no valid turnover. It arrives later, from
//     WM's SendMemberReport push (stored by dealid, confirmed every 5 s) or, failing that, from the same report.
//
// WM settles a whole round as one payout, so the report is read per wallet transaction (user + betwalletid),
// not per bet.
//
// This is not the generic sweep.Runner: a settle here is a synthetic one over a group of dealids with a net
// total, which no per-bet Source can express. It does reuse the queues and the cluster tick locks.
const (
	ValidTick   = 5 * time.Second
	ReportTick  = 30 * time.Second // WM allows one report call per 30 s
	maxAge      = 24 * time.Hour
	scanBatch   = 500
	reportSpan  = 23 * time.Hour // WM refuses a query spanning more than a day
	overlap     = 2 * time.Second
	tickExpiry  = 3 * time.Minute
	validTTL    = 48 * time.Hour
	gateSeconds = 10

	// Legacy Redis keys, shared with the old gateway.
	SettleKey  = "wallet:wm:settle_pending"
	CursorKey  = "wallet:wm:settle_cursor"
	ValidKey   = "wallet:wm:vb_pending"
	vbCursor   = "wallet:wm:vb_cursor" // unused; the valid-bet queue has no stream
	validPfx   = "wallet:wm:validbet:"
	gateKey    = "wallet:wm:report_gate"
	reportTime = "20060102150405"      // request format
	settleTime = "2006-01-02 15:04:05" // the "settime" field of a row
)

// cst is WM's own clock (+8, no DST): the report's request window and its settime are in it, whatever the
// server's zone. (The legacy gateway once used the server zone and stalled its cursor for it.)
var cst = time.FixedZone("CST", 8*3600)

// Store is what the WM callbacks and the sweeper share: the two queues and the valid amounts WM pushed.
type Store struct {
	Settle, ValidBet *sweep.Queue
	rds              *redis.Redis
}

func NewStore(rds *redis.Redis) *Store {
	return &Store{
		Settle:   sweep.NewQueueKeys(rds, SettleKey, CursorKey),
		ValidBet: sweep.NewQueueKeys(rds, ValidKey, vbCursor),
		rds:      rds,
	}
}

// PutValid remembers the valid turnover WM pushed for a bet dealid.
func (s *Store) PutValid(ctx context.Context, dealid string, v float64) error {
	return s.rds.SetexCtx(ctx, validPfx+dealid, strconv.FormatFloat(v, 'f', -1, 64), int(validTTL.Seconds()))
}

// Valid is the amount stored by PutValid.
func (s *Store) Valid(ctx context.Context, dealid string) (float64, bool, error) {
	v, err := s.rds.GetCtx(ctx, validPfx+dealid)
	if err != nil || v == "" {
		return 0, false, err
	}
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil, err
}

// gate lets one instance in per 10 s: WM throttles the report, and every instance ticks.
func (s *Store) gate(ctx context.Context) (bool, error) {
	return s.rds.SetnxExCtx(ctx, gateKey, "1", gateSeconds)
}

// The sweeper's sockets. *walletflow.Flow, *orders.Store and *lock.Locker implement them.
type (
	Wallet interface {
		WithUser(ctx context.Context, userID int64, fn func(ctx context.Context) error) error
		Settle(ctx context.Context, in walletflow.SettleIn) (*walletflow.Balance, error)
		ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
	}
	Orders interface {
		ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
		LastByRoundID(ctx context.Context, username, roundID string) (*orders.Info, error)
		Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
		SetIntID(ctx context.Context, username, orderKey string, id int64) error
		IntID(ctx context.Context, username, orderKey string) int64
	}
	TickLock interface {
		TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool)
	}
)

type Sweeper struct {
	st    *Store
	w     Wallet
	o     Orders
	tl    TickLock
	cfg   *vendorcfg.Store
	http  call.HTTPDoer
	newID func() string
	now   func() time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

func NewSweeper(st *Store, w Wallet, o Orders, tl TickLock, cfg *vendorcfg.Store, h call.HTTPDoer, newID func() string) *Sweeper {
	return &Sweeper{st: st, w: w, o: o, tl: tl, cfg: cfg, http: h, newID: newID, now: time.Now, done: make(chan struct{})}
}

// Start ticks until Stop; it blocks, as service.Service expects.
func (s *Sweeper) Start() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	defer cancel()
	logx.Infof("[sweep|wm] started: valid-bet every %v, report every %v", ValidTick, ReportTick)
	v, r := time.NewTicker(ValidTick), time.NewTicker(ReportTick)
	defer v.Stop()
	defer r.Stop()
	for {
		select {
		case <-ctx.Done():
			logx.Info("[sweep|wm] stopped")
			return
		case <-v.C:
			s.locked(ctx, "wm:vb", s.TickValid)
		case <-r.C:
			s.locked(ctx, "wm:settle", s.TickReport)
		}
	}
}

func (s *Sweeper) Stop() {
	if s.cancel != nil {
		s.cancel()
		<-s.done
	}
}

// locked runs one tick if this instance wins the cluster lock (the legacy lock names, so old and new agree).
func (s *Sweeper) locked(ctx context.Context, name string, fn func(context.Context)) {
	if unlock, ok := s.tl.TryLock(ctx, "rs:gc:sweep:"+name, tickExpiry); ok {
		defer unlock()
		fn(ctx)
	}
}

// ---- valid turnover from SendMemberReport ---------------------------------------------------------

// TickValid confirms the valid turnover WM pushed, for bets whose round the callback already settled.
func (s *Sweeper) TickValid(ctx context.Context) {
	n, err := s.st.ValidBet.Count(ctx)
	if err != nil {
		logx.Errorf("[sweep|wm] reading the valid-bet queue failed: %v", err)
		return
	}
	if n > 0 {
		s.confirmPushed(ctx)
	}
	dropStale(ctx, s.st.ValidBet, s.now(), "valid turnover never arrived")
}

func (s *Sweeper) confirmPushed(ctx context.Context) {
	queued, err := s.st.ValidBet.Stale(ctx, s.now().UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|wm] scanning the valid-bet queue failed: %v", err)
		return
	}
	for _, p := range queued {
		valid, ok, err := s.st.Valid(ctx, p.BetNo)
		if err != nil || !ok {
			continue // SendMemberReport has not arrived yet
		}
		bet, _ := s.o.ByTransID(ctx, p.PlayerID, p.BetNo)
		if bet == nil {
			logx.Infof("[sweep|wm|u=%s|k=%s] the bet order is not known, left queued", p.PlayerID, p.BetNo)
			continue
		}
		// WM settles the round as one payout and the wallet knows that order by the credit's dealid. Confirm
		// against it (the round's latest record), not against this one leg: the pushed valid amount is the
		// round's total and would otherwise be cut down to one leg's stake.
		settle, _ := s.o.LastByRoundID(ctx, p.PlayerID, bet.RoundID)
		if settle == nil || settle.TransType != "settle" {
			continue // our side has not settled the round yet
		}
		err = s.confirm(ctx, p.PlayerID, walletflow.ConfirmIn{VenCode: Code, Username: p.PlayerID, GameKey: settle.GameKey, OrderKey: settle.TransId, Valid: valid})
		if err != nil {
			logx.Errorf("[sweep|wm|u=%s|k=%s] confirming the valid turnover failed, retried next tick: %v", p.PlayerID, p.BetNo, err)
			continue
		}
		_ = s.st.ValidBet.Dequeue(ctx, p.PlayerID, p.BetNo)
	}
}

// confirm calls ConfirmValid under the player's lock. A refusal by the wallet is final and counts as done (nil);
// only a failure to reach it is returned, so the caller retries.
func (s *Sweeper) confirm(ctx context.Context, player string, in walletflow.ConfirmIn) error {
	var cerr error
	if err := s.w.WithUser(ctx, walletflow.ParseUsername(player), func(ctx context.Context) error {
		cerr = s.w.ConfirmValid(ctx, in)
		return nil
	}); err != nil {
		return err
	}
	if _, isBiz := errors.AsType[*wallet.BizError](cerr); isBiz {
		logx.Errorf("[sweep|wm|u=%s|k=%s] wallet refused the valid amount, dropped: %v", player, in.OrderKey, cerr)
		return nil
	}
	return cerr
}

func dropStale(ctx context.Context, q *sweep.Queue, now time.Time, why string) {
	stale, err := q.Stale(ctx, now.Add(-maxAge).UnixMilli(), scanBatch)
	if err != nil {
		logx.Errorf("[sweep|wm] stale scan failed: %v", err)
		return
	}
	for _, p := range stale {
		logx.Errorf("[sweep|wm|u=%s|k=%s] dropped after %v: %s (queued %s)", p.PlayerID, p.BetNo, maxAge, why, time.UnixMilli(p.EnqueuedAtMs).Format(time.RFC3339))
		_ = q.Dequeue(ctx, p.PlayerID, p.BetNo)
	}
}

// ---- the report ------------------------------------------------------------------------------------

type reportRow struct {
	User           string `json:"user"`
	Bet            string `json:"bet"`
	ValidBet       string `json:"validbet"`
	WinLoss        string `json:"winLoss"`
	Gid            string `json:"gid"`
	Event          string `json:"event"`
	EventChild     string `json:"eventChild"`
	GameResult     string `json:"gameResult"`
	BetWalletId    string `json:"betwalletid"`
	ResultWalletId string `json:"resultwalletid"`
	Settime        string `json:"settime"`
}

// group is every report row of one wallet transaction (user + betwalletid). WM reports one row per bet
// selection: rows sharing a betwalletid are one wallet transaction and are summed into one settle; rows with
// different betwalletids in one round are separate bets and each settles on its own.
type group struct {
	User, Gid, Event, EventChild string
	Dealids                      []string
	Bet, WinLoss, Valid          float64
}

func (g *group) round() string { return g.Gid + "_" + g.Event + "_" + g.EventChild }

// TickReport pulls the settled-bet report since the cursor and reconciles both queues against it.
func (s *Sweeper) TickReport(ctx context.Context) {
	settleN, err1 := s.st.Settle.Count(ctx)
	validN, err2 := s.st.ValidBet.Count(ctx)
	if err := errors.Join(err1, err2); err != nil {
		logx.Errorf("[sweep|wm] reading the queues failed: %v", err)
		return
	}
	if settleN > 0 || validN > 0 { // WM throttles the report, so do not ask with nothing waiting
		s.consume(ctx)
	}
	dropStale(ctx, s.st.Settle, s.now(), "WM never reported the round settled")
}

func (s *Sweeper) consume(ctx context.Context) {
	cursor, err := s.st.Settle.Cursor(ctx)
	if err != nil {
		logx.Errorf("[sweep|wm] reading the cursor failed: %v", err)
		return
	}
	if cursor == 0 {
		cursor = s.bootstrap(ctx)
	}
	start := time.Unix(cursor, 0).In(cst)
	end := s.now().In(cst)
	if end.Sub(start) > reportSpan {
		end = start.Add(reportSpan)
	}
	if !end.After(start) {
		return
	}
	if ok, err := s.st.gate(ctx); err != nil || !ok {
		return // another instance asked within the last 10 s
	}
	cfg, err := LoadConfig(ctx, s.cfg)
	if err != nil {
		logx.Errorf("[sweep|wm] no WM config: %v", err)
		return
	}
	rows, err := s.report(ctx, cfg, start, end)
	if err != nil {
		logx.Errorf("[sweep|wm] report failed, cursor stays: %v", err)
		return
	}

	// Advance to the end of the window asked, not just to the newest row: a quiet stretch must not pin the
	// cursor (the legacy sweeper once stood still for hours on that).
	next := end.Unix()
	groups := map[string]*group{}
	for _, r := range rows {
		if t, err := time.ParseInLocation(settleTime, r.Settime, cst); err == nil && t.Unix() > next {
			next = t.Unix()
		}
		if r.BetWalletId == "" || strings.Contains(r.GameResult, "cancel") {
			continue // no bet legs, or a cancelled round: TimeoutBetReturn or the age-out handles it
		}
		k := r.User + "|" + r.BetWalletId
		g := groups[k]
		if g == nil {
			g = &group{User: r.User, Gid: r.Gid, Event: r.Event, EventChild: r.EventChild}
			groups[k] = g
		}
		bet, _ := strconv.ParseFloat(r.Bet, 64)
		wl, _ := strconv.ParseFloat(r.WinLoss, 64)
		vb, _ := strconv.ParseFloat(r.ValidBet, 64)
		g.Bet, g.WinLoss, g.Valid = g.Bet+bet, g.WinLoss+wl, g.Valid+vb
		for d := range strings.SplitSeq(r.BetWalletId, ",") {
			if d = strings.TrimSpace(d); d != "" && !slices.Contains(g.Dealids, d) {
				g.Dealids = append(g.Dealids, d)
			}
		}
	}
	settled, confirmed := 0, 0
	for _, g := range groups {
		if s.settleGroup(ctx, cfg.Currency, g) {
			settled++
		}
		if s.confirmGroup(ctx, g) {
			confirmed++
		}
	}
	save := max(next-int64(overlap/time.Second), cursor)
	if err := s.st.Settle.SetCursor(ctx, save); err != nil {
		logx.Errorf("[sweep|wm] saving the cursor failed: %v", err)
	}
	if len(rows) > 0 {
		logx.Infof("[sweep|wm] report rows=%d groups=%d settled=%d valid-confirmed=%d cursor %d->%d", len(rows), len(groups), settled, confirmed, cursor, save)
	}
}

// bootstrap starts from just before the oldest waiting bet (never further back than a day), else now.
func (s *Sweeper) bootstrap(ctx context.Context) int64 {
	now := s.now().Unix()
	ms, ok, err := s.st.Settle.EarliestMs(ctx)
	if err != nil || !ok {
		return now
	}
	return max(ms/1000-int64(overlap/time.Second), now-int64(maxAge/time.Second))
}

// settleGroup settles a group whose bets are still waiting for WM's credit. True if it settled.
func (s *Sweeper) settleGroup(ctx context.Context, currency string, g *group) bool {
	if len(g.Dealids) == 0 {
		return false
	}
	if q, err := s.st.Settle.Queued(ctx, g.User, g.Dealids); err != nil || len(q) == 0 {
		return false // the callback settled it already, or the bets are not ours
	}
	did := false
	err := s.w.WithUser(ctx, walletflow.ParseUsername(g.User), func(ctx context.Context) error {
		queued, err := s.st.Settle.Queued(ctx, g.User, g.Dealids) // again, under the lock
		if err != nil {
			return err
		}
		var pending []string
		for _, d := range g.Dealids {
			if queued[d] {
				pending = append(pending, d)
			}
		}
		if len(pending) == 0 {
			return nil
		}
		dequeue := func() {
			for _, d := range pending {
				_ = s.st.Settle.Dequeue(ctx, g.User, d)
			}
		}
		// A group has no real credit dealid of its own (a pure loss never gets one, and several groups can share
		// one), so its settle gets a stable id built from its bet dealids.
		sorted := slices.Clone(g.Dealids)
		slices.Sort(sorted)
		transferNo := strings.Join(sorted, "-") + "_settle"
		if o, _ := s.o.ByTransID(ctx, g.User, transferNo); o != nil {
			dequeue() // an earlier pass settled it and stopped before dequeueing
			did = true
			return nil
		}
		// The wallet finds the order to close by the bet's internal id; this id was never created, so point it
		// at the first known bet of the group.
		var src *orders.Info
		for _, d := range pending {
			if o, _ := s.o.ByTransID(ctx, g.User, d); o != nil {
				src = o
				break
			}
		}
		if src != nil {
			if id := s.o.IntID(ctx, g.User, src.TransId); id > 0 {
				_ = s.o.SetIntID(ctx, g.User, transferNo, id)
			}
		}
		// The wallet wants the GROSS credit (stake back plus net win, 0 for a total loss); WM's winLoss is net.
		after, err := s.w.Settle(ctx, walletflow.SettleIn{
			VenCode: Code, Username: g.User, GameKey: g.Gid, OrderKey: transferNo, Currency: currency,
			Payout: g.Bet + g.WinLoss, Valid: g.Valid, UpdateValid: true,
		})
		if err != nil {
			return fmt.Errorf("settle %s: %w", transferNo, err)
		}
		info := &orders.Info{
			TransId: transferNo, RoundID: g.round(), UserID: g.User, Currency: currency, Amount: money.ToMinor(g.WinLoss),
			TransType: "settle", GameKey: g.Gid, BalanceNew: after.Minor, CreateTime: s.now(), UpdateTime: s.now(),
			Status: orders.StatusSettled, IntTransId: s.newID(), WalletLogId: strconv.FormatInt(after.OrderID, 10),
		}
		if src != nil {
			info.OrderID, info.LastIntTransId = src.TransId, src.IntTransId
		}
		s.o.Save(ctx, info, nil, nil, "")
		dequeue()
		did = true
		logx.Infof("[sweep|wm|u=%s] settled round=%s dealids=%v bet=%.4f winloss=%.4f valid=%.4f", g.User, g.round(), pending, g.Bet, g.WinLoss, g.Valid)
		return nil
	})
	if err != nil {
		logx.Errorf("[sweep|wm|u=%s] round %s not settled, stays queued: %v", g.User, g.round(), err)
		return false
	}
	return did
}

// confirmGroup gives the report's valid turnover to the group's bets that wait for it. True if it confirmed any.
func (s *Sweeper) confirmGroup(ctx context.Context, g *group) bool {
	if len(g.Dealids) == 0 {
		return false
	}
	queued, err := s.st.ValidBet.Queued(ctx, g.User, g.Dealids)
	if err != nil || len(queued) == 0 {
		return false
	}
	n := 0
	for _, d := range g.Dealids {
		if !queued[d] {
			continue
		}
		in := walletflow.ConfirmIn{VenCode: Code, Username: g.User, GameKey: g.Gid, OrderKey: d, Valid: g.Valid}
		if o, _ := s.o.ByTransID(ctx, g.User, d); o != nil && o.Amount != 0 { // the stake: the wallet refuses more
			in.BetCap = money.ToYuan(abs(o.Amount))
		}
		if err := s.confirm(ctx, g.User, in); err != nil {
			logx.Errorf("[sweep|wm|u=%s|k=%s] confirming the report's valid turnover failed, retried: %v", g.User, d, err)
			continue
		}
		_ = s.st.ValidBet.Dequeue(ctx, g.User, d)
		n++
	}
	return n > 0
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func (s *Sweeper) report(ctx context.Context, cfg Config, start, end time.Time) ([]reportRow, error) {
	form := url.Values{
		"cmd": {"GetDateTimeReport"}, "vendorId": {cfg.VendorId}, "signature": {cfg.Signature},
		"startTime": {start.Format(reportTime)}, "endTime": {end.Format(reportTime)},
		"timestamp": {strconv.FormatInt(s.now().Unix(), 10)},
		"timetype":  {"1"}, // by settle time
		"datatype":  {"0"}, // win/loss report
	}
	_, raw, err := call.Do(ctx, s.http, "POST", cfg.BaseAPIURL, []byte(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return nil, fmt.Errorf("wm: GetDateTimeReport: %w", err)
	}
	var r struct {
		ErrorCode    int         `json:"errorCode"`
		ErrorMessage string      `json:"errorMessage"`
		Result       []reportRow `json:"result"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("wm: parse GetDateTimeReport: %w body=%s", err, raw)
	}
	if r.ErrorCode != 0 && r.ErrorCode != 107 { // 107: succeeded, nothing found
		return nil, fmt.Errorf("wm: GetDateTimeReport errorCode=%d msg=%s", r.ErrorCode, r.ErrorMessage)
	}
	return r.Result, nil
}
