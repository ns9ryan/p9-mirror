package vg

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// VG's win callback carries no valid turnover. After a settle the callback queues the bet; this source asks
// VG's /vg/bet/users about each queued bet, and the sweeper confirms the valid amount it reports.
//
// Unlike a report with a cursor, VG is asked bet by bet, and allows one call per 3 seconds.
const (
	SweepInterval = time.Minute
	callGap       = 3 * time.Second
	// perTick bounds one tick to about a minute of calls (the tick lock lasts 3 minutes). The oldest bets go first.
	// ponytail: if the oldest perTick bets are ones VG has no settled row for, the later ones wait for the 24h age-out.
	perTick = 20

	// The legacy Redis key; the cursor is unused (no report stream), the key only keeps the queue's shape.
	PendingKey = "wallet:vg:vb_pending"
	CursorKey  = "wallet:vg:vb_cursor"
)

// BetOrders finds the bet order a callback recorded (the game key the wallet knows the bet by).
type BetOrders interface {
	ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
}

type Source struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	q      *sweep.Queue
	orders BetOrders
	now    func() time.Time
	sleep  func(ctx context.Context, d time.Duration)
}

func NewSource(cfg *vendorcfg.Store, h call.HTTPDoer, q *sweep.Queue, o BetOrders) *Source {
	return &Source{cfg: cfg, http: h, q: q, orders: o, now: time.Now, sleep: pause}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (s *Source) Name() string    { return "vg" }
func (s *Source) VenCode() string { return Code }

type betRow struct {
	BetID    string  `json:"betid"`
	Valid    float64 `json:"valid"`
	Bet      float64 `json:"bet"`
	TableIdx string  `json:"tableidx"`
}

// Fetch looks up the oldest queued bets one by one. The cursor means nothing here and is returned as it came.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	queued, err := s.q.Stale(ctx, s.now().UnixMilli(), perTick)
	if err != nil {
		return nil, cursor, err
	}
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, cursor, err
	}
	var rounds []sweep.Round
	for i, p := range queued {
		if i > 0 {
			s.sleep(ctx, callGap)
		}
		if ctx.Err() != nil {
			break
		}
		row, err := s.bet(ctx, cfg, p.BetNo)
		if err != nil {
			logx.WithContext(ctx).Errorf("[sweep|vg|u=%s|k=%s] /vg/bet/users failed: %v", p.PlayerID, p.BetNo, err)
			continue
		}
		if row == nil {
			continue // VG has no settled row for it yet
		}
		game := row.TableIdx
		if o, _ := s.orders.ByTransID(ctx, p.PlayerID, p.BetNo); o != nil && o.GameKey != "" {
			game = o.GameKey // the game the callback booked the bet under is the one the wallet knows
		}
		valid := row.Valid
		rounds = append(rounds, sweep.Round{
			PlayerID: p.PlayerID, RoundNo: p.BetNo, GameKey: game,
			Items: []sweep.Item{{BetNo: p.BetNo, Outcome: sweep.Won, Bet: row.Bet, Valid: &valid, ValidOnly: true}},
		})
	}
	return rounds, cursor, nil
}

// bet asks VG for one settled bet. (nil, nil) means VG has no row for it yet.
func (s *Source) bet(ctx context.Context, cfg Config, betID string) (*betRow, error) {
	if cfg.APIBaseURL == "" || cfg.Agent == "" || cfg.APIKey == "" {
		return nil, fmt.Errorf("vg: bet/users api is not configured")
	}
	// The signature covers the values as strings; the body carries the numbers as numbers (VG's doc).
	sign := BuildSign(map[string]string{"agent": cfg.Agent, "betid": betID, "page_num": "1", "page_size": "10", "status": "4"}, cfg.APIKey)
	body, _ := json.Marshal(map[string]any{"agent": cfg.Agent, "betid": betID, "page_num": 1, "page_size": 10, "status": 4, "sign": sign})
	url := strings.TrimRight(strings.TrimSpace(cfg.APIBaseURL), "/") + "/vg/bet/users"
	_, raw, err := call.PostJSON(ctx, s.http, url, body, nil)
	if err != nil {
		return nil, err
	}
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			BetDetail []betRow `json:"betdetail"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("parse bet/users: %w body=%s", err, raw)
	}
	if env.Code != 1000 {
		return nil, fmt.Errorf("bet/users code=%d msg=%s", env.Code, env.Message)
	}
	rows := env.Data.BetDetail
	for i := range rows {
		if rows[i].BetID == betID {
			return &rows[i], nil
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil // legacy: a single bet id query, take what VG answered
}
