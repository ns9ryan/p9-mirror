package pp

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"sync"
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

// PP calls /result only when the player wins, and /endRound is optional on its side, so a losing round can
// leave its bet open. The /bet callback queues the round; this source reads PP's finished-rounds Data Feed and
// the sweeper settles (or, for a void round, cancels) the bet that opened each queued round it finds.
const (
	// SweepInterval: PP allows one Data Feed call per minute per API account.
	SweepInterval = time.Minute
	timepointGap  = 2000 // ms re-read before the oldest waiting round
	maxAge        = 24 * time.Hour

	// PendingKey is the legacy queue; the feed cursors (one per portfolio, in ms) are TimepointPrefix + type.
	PendingKey      = "wallet:pp:settle:pending"
	CursorKey       = "wallet:pp:settle:cursor" // unused: PP's own per-portfolio timepoints replace it
	TimepointPrefix = "wallet:pp:settle:timepoint:"

	// SweepKeyPrefix names the record a sweeper-closed round leaves in the player's order list.
	SweepKeyPrefix = "pp_sweep_"
)

// Round statuses of the feed.
const (
	statusInProgress = "I"
	statusCompleted  = "C"
	statusCancelled  = "F"
)

// The sweeper's sockets: *orders.Store.
type Orders interface {
	OpenBets(ctx context.Context, username, roundID string) ([]*orders.Info, error)
	Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
}

type Source struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	q      *sweep.Queue
	orders Orders
	rds    *redis.Redis
	newID  func() string
	now    func() time.Time

	mu   sync.Mutex
	tick uint64 // each Fetch polls one portfolio, round-robin
}

func NewSource(cfg *vendorcfg.Store, h call.HTTPDoer, q *sweep.Queue, o Orders, rds *redis.Redis, newID func() string) *Source {
	return &Source{cfg: cfg, http: h, q: q, orders: o, rds: rds, newID: newID, now: time.Now}
}

func (s *Source) Name() string    { return "pp" }
func (s *Source) VenCode() string { return Code }

// FeedRow is one finished round of the game rounds feed.
type FeedRow struct {
	UserID   string // extPlayerID: our account name
	RoundID  string // playSessionID: the roundId of the callbacks
	GameID   string
	Bet, Win float64
	Currency string
	Status   string
}

// dataTypes are the portfolios to poll; without dataType PP returns RNG slots only, so live tables must be named.
func (c Config) dataTypes() []string {
	var out []string
	for _, t := range c.DataFeedTypes {
		if t = strings.ToUpper(strings.TrimSpace(t)); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return []string{"RNG"}
	}
	return out
}

// Fetch polls one portfolio's feed from its saved timepoint and keeps the finished rounds we are waiting for.
// The runner's cursor means nothing here and is returned as it came.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	cfg, err := LoadConfig(ctx, s.cfg)
	if err != nil {
		return nil, cursor, err
	}
	if cfg.DataFeedURL == "" || cfg.SecureLogin == "" || cfg.APIPassword == "" {
		return nil, cursor, fmt.Errorf("pp: data_feed_url / secure_login / api_password not configured")
	}
	types := cfg.dataTypes()
	s.mu.Lock()
	dt := types[s.tick%uint64(len(types))]
	s.tick++
	s.mu.Unlock()

	tp := s.timepoint(ctx, dt)
	rows, next, err := s.feed(ctx, cfg, tp, dt)
	if err != nil {
		return nil, cursor, err
	}
	if next > tp {
		if err := s.rds.SetCtx(ctx, TimepointPrefix+dt, strconv.FormatInt(next, 10)); err != nil {
			logx.WithContext(ctx).Errorf("[sweep|pp] saving the %s timepoint failed: %v", dt, err)
		}
	}

	var rounds []sweep.Round
	for _, r := range rows {
		if r.Status == statusInProgress {
			continue
		}
		// The feed carries every round of the brand, free-spin sessions and rounds a callback already closed
		// included. Only the rounds we still have queued are ours.
		queued, err := s.q.Queued(ctx, r.UserID, []string{r.RoundID})
		if err != nil || !queued[r.RoundID] {
			continue
		}
		open, _ := s.orders.OpenBets(ctx, r.UserID, r.RoundID)
		if len(open) == 0 {
			_ = s.q.Dequeue(ctx, r.UserID, r.RoundID) // a callback closed it between the feed and now
			continue
		}
		rounds = append(rounds, s.round(r, open[0]))
	}
	logx.WithContext(ctx).Infof("[sweep|pp] feed %s rows=%d ours=%d timepoint %d->%d", dt, len(rows), len(rounds), tp, next)
	return rounds, cursor, nil
}

// timepoint is where to read the feed from: the saved one, but never before the oldest round still waiting
// (the legacy sweeper kept every cursor near "now" while the queue was empty; this is the same, lazily) and
// never further back than a day.
func (s *Source) timepoint(ctx context.Context, dt string) int64 {
	now := s.now().UnixMilli()
	saved := int64(0)
	if v, err := s.rds.GetCtx(ctx, TimepointPrefix+dt); err == nil && v != "" {
		saved, _ = strconv.ParseInt(v, 10, 64)
	}
	from := now
	if ms, ok, err := s.q.EarliestMs(ctx); err == nil && ok {
		from = max(ms-timepointGap, now-maxAge.Milliseconds())
	}
	return max(saved, from)
}

func (s *Source) round(r FeedRow, open *orders.Info) sweep.Round {
	game := open.GameKey
	if game == "" {
		game = open.GameID
	}
	if game == "" {
		game = r.GameID
	}
	stake := money.ToYuan(open.Amount)
	orderID := open.OrderID
	if orderID == "" {
		orderID = open.TransId
	}
	it := sweep.Item{BetNo: r.RoundID, OrderKey: open.TransId, Bet: stake, Credit: r.Win, Outcome: sweep.Won}
	status, key := orders.StatusSettled, SweepKeyPrefix+r.RoundID
	switch {
	case r.Status == statusCancelled:
		it.Cancel, it.Outcome, it.Credit = true, sweep.Refund, 0
		status, key = orders.StatusCancelled, SweepKeyPrefix+"refund_"+r.RoundID
	case r.Win <= 0:
		it.Outcome, status = sweep.Lost, 4
	}
	// The record a closed round leaves; its OrderID is the bet's, which is how the bet stops counting as open.
	it.After = func(ctx context.Context, it sweep.Item, bal *walletflow.Balance) {
		amount := money.ToMinor(r.Win)
		if it.Cancel {
			amount = money.ToMinor(stake)
		}
		now := s.now()
		s.orders.Save(ctx, &orders.Info{
			TransId: key, OrderID: orderID, UserID: r.UserID, RoundID: r.RoundID, GameID: game, GameKey: game, Amount: amount,
			Currency: bal.Currency, TransType: map[bool]string{true: "refund", false: "settle"}[it.Cancel], BalanceNew: bal.Minor,
			IntTransId: s.newID(), WalletLogId: strconv.FormatInt(bal.OrderID, 10), Status: status, CreateTime: now, UpdateTime: now,
		}, r, nil, "")
	}
	return sweep.Round{PlayerID: r.UserID, RoundNo: r.RoundID, GameKey: game, Items: []sweep.Item{it}}
}

// feed reads /gamerounds/finished/ from timepoint. PP answers at most 10 minutes per call.
func (s *Source) feed(ctx context.Context, cfg Config, timepoint int64, dataType string) ([]FeedRow, int64, error) {
	q := url.Values{"login": {cfg.SecureLogin}, "password": {cfg.APIPassword}}
	if timepoint > 0 {
		q.Set("timepoint", strconv.FormatInt(timepoint, 10))
	}
	// One portfolio per request. RNG is what PP answers without the parameter, so it is left off rather than
	// naming a portfolio the account may not have been granted.
	if dataType != "" && dataType != "RNG" {
		q.Set("dataType", dataType)
	}
	_, body, err := call.Do(ctx, s.http, "GET", strings.TrimRight(cfg.DataFeedURL, "/")+"/gamerounds/finished/?"+q.Encode(), nil,
		map[string]string{"Cache-Control": "no-cache"})
	if err != nil {
		return nil, timepoint, fmt.Errorf("pp: game rounds feed: %w", err)
	}
	rows, next, err := ParseFeed(string(body))
	if err != nil {
		return nil, timepoint, err
	}
	if next == 0 {
		next = timepoint
	}
	return rows, next, nil
}

// ParseFeed reads the CSV feed: line 1 is "timepoint=<ms>", line 2 the header, the rest are rows. Columns are
// found by name, because their order shifts with the options asked for.
func ParseFeed(body string) ([]FeedRow, int64, error) {
	body = strings.TrimLeft(body, "\uFEFF \r\n\t")
	if body == "" {
		return nil, 0, fmt.Errorf("pp: empty game rounds feed response")
	}
	head, rest, _ := strings.Cut(body, "\n")
	head = strings.TrimSpace(head)
	if !strings.HasPrefix(head, "timepoint=") {
		return nil, 0, fmt.Errorf("pp: unexpected game rounds feed response: %.200s", body)
	}
	tp, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(head, "timepoint=")), 10, 64)
	if err != nil {
		return nil, 0, fmt.Errorf("pp: parse feed timepoint: %w", err)
	}
	if strings.TrimSpace(rest) == "" {
		return nil, tp, nil
	}
	rd := csv.NewReader(strings.NewReader(rest))
	rd.FieldsPerRecord = -1
	rd.LazyQuotes = true
	header, err := rd.Read()
	if err != nil {
		return nil, tp, fmt.Errorf("pp: read feed header: %w", err)
	}
	col := make(map[string]int, len(header))
	for i, n := range header {
		col[strings.TrimSpace(n)] = i
	}
	get := func(row []string, name string) string {
		if i, ok := col[name]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	var out []FeedRow
	for {
		row, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue // a malformed row is skipped
		}
		u, r := get(row, "extPlayerID"), get(row, "playSessionID")
		if u == "" || r == "" {
			continue
		}
		bet, _ := strconv.ParseFloat(get(row, "bet"), 64)
		win, _ := strconv.ParseFloat(get(row, "win"), 64)
		out = append(out, FeedRow{UserID: u, RoundID: r, GameID: get(row, "gameID"), Bet: bet, Win: win, Currency: get(row, "currency"), Status: get(row, "status")})
	}
	return out, tp, nil
}
