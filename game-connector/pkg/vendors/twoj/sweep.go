package twoj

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

	"github.com/zeromicro/go-zero/core/logx"
)

// 2J does not retry a callback it got a 200 for, so a round whose payout we never applied stays open. Each
// round is queued by its first bet (member user|draw_id); this source reads 2J's betting history for the
// rounds that have waited long enough and the sweeper settles them from it. A history row's gain_amount is the
// player's net for the round, so crediting stake + gain gives what the callbacks would have summed to.
const (
	SweepInterval = 5 * time.Minute
	minAge        = 3 * time.Minute // history only lists finished rounds; the callbacks get a head start
	maxLookback   = 24 * time.Hour
	scanBatch     = 500
	pageSize      = 1000

	// The legacy Redis keys (the queue key starts "wallet:" twice, as the legacy code built it).
	PendingKey = "wallet:wallet:2j:settle:pending"
	CursorKey  = "wallet:wallet:2j:settle:cursor" // unused: the look-back comes from the oldest queued round
)

// HistoryRow is one finished round of /api/all/history. Amounts are li; GainAmount is the player's net.
type HistoryRow struct {
	DrawID         string `json:"draw_id"`
	GameID         int    `json:"game_id"`
	OpID           string `json:"op_id"`
	BetAmount      int64  `json:"bet_amount"`
	ValidBetAmount int64  `json:"valid_bet_amount"`
	GainAmount     int64  `json:"gain_amount"`
	EndAt          int64  `json:"end_at"`
}

// The sweeper's sockets: *orders.Store and *walletflow.Flow.
type (
	Orders interface {
		LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
		Save(ctx context.Context, o *orders.Info, req, rsp any, errReason string)
	}
	Appender interface {
		Append(ctx context.Context, in walletflow.AppendIn) (*walletflow.Balance, error)
	}
)

type Source struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	q      *sweep.Queue
	orders Orders
	flow   Appender
	rounds *Rounds
	newID  func() string
	now    func() time.Time
}

func NewSource(cfg *vendorcfg.Store, h call.HTTPDoer, q *sweep.Queue, o Orders, f Appender, r *Rounds, newID func() string) *Source {
	return &Source{cfg: cfg, http: h, q: q, orders: o, flow: f, rounds: r, newID: newID, now: time.Now}
}

func (s *Source) Name() string    { return "2j" }
func (s *Source) VenCode() string { return Code }

// Fetch looks up the history of the rounds that have waited minAge and matches it to them. The cursor means
// nothing here and is returned as it came.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	now := s.now()
	pending, err := s.q.Stale(ctx, now.Add(-minAge).UnixMilli(), scanBatch)
	if err != nil {
		return nil, cursor, err
	}
	if len(pending) == 0 {
		return nil, cursor, nil
	}
	oldest := pending[0].EnqueuedAtMs
	for _, p := range pending {
		oldest = min(oldest, p.EnqueuedAtMs)
	}
	from := max(oldest/1000-60, now.Add(-maxLookback).Unix())
	rows, err := s.history(ctx, from, now.Unix())
	if err != nil {
		return nil, cursor, err
	}

	var rounds []sweep.Round
	for _, p := range pending {
		last, _ := s.orders.LastByOrderID(ctx, p.PlayerID, p.BetNo)
		if last == nil {
			continue
		}
		var row *HistoryRow
		for i := range rows {
			if rows[i].OpID == p.PlayerID && strconv.Itoa(rows[i].GameID) == last.GameKey && drawMatches(p.BetNo, rows[i].DrawID) {
				row = &rows[i]
				break
			}
		}
		if row == nil {
			continue
		}
		rounds = append(rounds, sweep.Round{
			PlayerID: p.PlayerID, RoundNo: p.BetNo, GameKey: last.GameKey,
			Items: []sweep.Item{s.item(p.PlayerID, p.BetNo, last, *row)},
		})
	}
	return rounds, cursor, nil
}

// drawMatches: the history's draw_id is ours, or the last "-" segment of ours (batch games report
// "1000006" for "2040-…-1000006").
func drawMatches(callbackDraw, historyDraw string) bool {
	return historyDraw != "" && (callbackDraw == historyDraw || strings.HasSuffix(callbackDraw, "-"+historyDraw))
}

const liPerYuan = 1000.0

// item builds the settle of one round. The round is only settled while its order is still open; for one a
// callback already settled or cancelled the wallet answers "already settled" and the runner drops it.
func (s *Source) item(user, draw string, last *orders.Info, row HistoryRow) sweep.Item {
	stake := money.ToYuan(last.Amount)
	bet, gain, valid := float64(row.BetAmount)/liPerYuan, float64(row.GainAmount)/liPerYuan, float64(row.ValidBetAmount)/liPerYuan
	it := sweep.Item{BetNo: draw, Outcome: sweep.Won, Valid: &valid}
	credit := func() float64 { return max(stake+gain, 0) } // net result = gain, and the stake was taken at bet time
	it.Bet, it.Credit = stake, credit()
	if gain < 0 && stake+gain < 0 {
		logx.Infof("[sweep|2j|u=%s|k=%s] payout would be negative (stake=%.3f gain=%.3f), settled as 0", user, draw, stake, gain)
	}

	// Fishing holds less than it really bets: raise the order to the real bet first, as the callback does.
	it.Before = func(ctx context.Context, it *sweep.Item) {
		if bet > stake {
			if _, err := s.flow.Append(ctx, walletflow.AppendIn{VenCode: Code, Username: user, GameKey: last.GameKey, OrderKey: draw, RoundNo: draw,
				Currency: last.Currency, Extra: bet - stake}); err != nil {
				logx.Infof("[sweep|2j|u=%s|k=%s] raising the stake failed, settled on the booked stake: %v", user, draw, err)
			} else {
				stake = bet
				it.Bet, it.Credit = stake, credit()
			}
		}
		v := math.Min(valid, stake)
		it.Valid = &v
	}
	// A payout callback that arrives after this must not credit again.
	it.After = func(ctx context.Context, it sweep.Item, bal *walletflow.Balance) {
		if err := s.rounds.Set(ctx, user, draw, Round{Stake: stake, Paid: it.Credit, Final: true}); err != nil {
			logx.WithContext(ctx).Errorf("[sweep|2j|u=%s|k=%s] saving the round state failed: %v", user, draw, err)
		}
		s.orders.Save(ctx, &orders.Info{
			TransId: "sweep|" + draw, OrderID: draw, RoundID: draw, UserID: user, GameID: last.GameKey, GameKey: last.GameKey,
			Amount: money.ToMinor(stake), Currency: last.Currency, TransType: "settle", BalanceNew: bal.Minor, CreateTime: s.now(), UpdateTime: s.now(),
			Status: orders.StatusSettled, IntTransId: s.newID(), LastIntTransId: last.IntTransId, WalletLogId: strconv.FormatInt(bal.OrderID, 10),
		}, row, nil, "")
	}
	return it
}

// history returns every round that ended in [fromSec, toSec]. The API takes windows of at most an hour inside
// one UTC day, so the range is cut into such pieces.
func (s *Source) history(ctx context.Context, fromSec, toSec int64) ([]HistoryRow, error) {
	cfg, err := LoadConfig(ctx, s.cfg)
	if err != nil {
		return nil, err
	}
	var out []HistoryRow
	for start := fromSec; start < toSec; {
		end := start + 3600
		if midnight := (start/86400 + 1) * 86400; end >= midnight {
			end = midnight - 1
		}
		end = min(end, toSec)
		rows, err := s.window(ctx, cfg, start, end)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		start = end + 1
	}
	return out, nil
}

func (s *Source) window(ctx context.Context, cfg Config, start, end int64) ([]HistoryRow, error) {
	var out []HistoryRow
	for page := 1; ; page++ {
		var r struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data struct {
				Items []HistoryRow `json:"items"`
				Total int          `json:"total"`
			} `json:"data"`
		}
		if err := s.call(ctx, cfg, map[string]any{"time_start": start, "time_end": end, "time_type": 1, "page": page, "page_size": pageSize}, &r); err != nil {
			return nil, err
		}
		if r.Code != 200 {
			return nil, fmt.Errorf("2j history: code=%d msg=%s", r.Code, r.Msg)
		}
		out = append(out, r.Data.Items...)
		if len(r.Data.Items) < pageSize || len(out) >= r.Data.Total {
			return out, nil
		}
	}
}

// call posts {ts, mch_id, data, sign}; sign = md5(compact sorted data JSON + ts + key).
func (s *Source) call(ctx context.Context, cfg Config, data map[string]any, out any) error {
	if cfg.ReportURL == "" || cfg.MchID == "" || cfg.SecretKey == "" {
		return fmt.Errorf("2j: report_url / mch_id / secret_key not configured")
	}
	mch, err := strconv.Atoi(cfg.MchID)
	if err != nil {
		return fmt.Errorf("2j: mch_id %q is not an integer", cfg.MchID)
	}
	dataJSON, _ := json.Marshal(data) // map keys marshal sorted and compact
	ts := s.now().Unix()
	body, _ := json.Marshal(map[string]any{"ts": ts, "mch_id": mch, "data": data, "sign": Sign(dataJSON, strconv.FormatInt(ts, 10), cfg.SecretKey)})
	_, raw, err := call.PostJSON(ctx, s.http, strings.TrimRight(cfg.ReportURL, "/")+"/api/all/history", body, nil)
	if err != nil {
		return fmt.Errorf("2j history: %w", err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("2j history: bad response: %w", err)
	}
	return nil
}
