package cq9

import (
	"context"
	"encoding/json"
	"fmt"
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
)

// CQ9 does not call back for a round it settled by itself. The callbacks that open a round queue it (wallet:cq9:settle:pending,
// the legacy key); this source reads CQ9's order view, and the runner settles the queued rounds that show up complete.
const (
	pageSize  = 500
	maxWindow = 23 * time.Hour // the order view allows a window of 23 hours
	scanBatch = 500
	overlap   = 2 * time.Second
)

// QueueName is the name of the queue (wallet:<name>:settle:pending).
const QueueName = "cq9"

// RoundOrders finds and rewrites the order a callback recorded.
type RoundOrders interface {
	LastByRoundID(ctx context.Context, username, roundID string) (*orders.Info, error)
	LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
	UpdateStatus(ctx context.Context, userID, transID string, status int, balanceNew int64) error
}

type Source struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	q      *sweep.Queue
	orders RoundOrders
	now    func() time.Time
}

func NewSource(cfg *vendorcfg.Store, h call.HTTPDoer, q *sweep.Queue, o RoundOrders) *Source {
	return &Source{cfg: cfg, http: h, q: q, orders: o, now: time.Now}
}

func (s *Source) Name() string    { return QueueName }
func (s *Source) VenCode() string { return WalletCode }

type orderViewRsp struct {
	Data struct {
		TotalSize int               `json:"TotalSize"`
		Data      []orderViewRecord `json:"Data"`
	} `json:"data"`
	Status struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"status"`
}

type orderViewRecord struct {
	Account    string  `json:"account"`
	Round      string  `json:"round"`
	Bet        float64 `json:"bet"`
	Win        float64 `json:"win"`
	Status     string  `json:"status"`
	CreateTime string  `json:"createtime"`
}

// Fetch asks CQ9's /gameboy/order/view for the window [cursor, now] (at most 23 hours) and returns the complete rounds that are
// queued. The cursor it asks the runner to keep stays below the oldest queued round, so a round that was still "running" when it
// first showed up is seen again once it completes.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, cursor, err
	}
	utcMinus4 := time.FixedZone("UTC-4", -4*60*60)
	start := time.Unix(cursor, 0).In(utcMinus4)
	end := s.now().In(utcMinus4)
	if end.Sub(start) > maxWindow {
		end = start.Add(maxWindow)
	}
	startStr, endStr := start.Format(time.RFC3339), end.Format(time.RFC3339)

	var all []orderViewRecord
	for page := 1; ; page++ {
		rsp, err := s.orderView(ctx, cfg, startStr, endStr, page)
		if err != nil {
			return nil, cursor, err
		}
		all = append(all, rsp.Data.Data...)
		if len(all) >= rsp.Data.TotalSize || len(rsp.Data.Data) == 0 {
			break
		}
	}

	// The cursor advances only over complete orders: one that is still "running" must not push it past its createtime, or it would
	// fall out of the window before it completes.
	next := cursor
	for _, o := range all {
		if o.Status != "complete" {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, o.CreateTime); err == nil && t.Unix() > next {
			next = t.Unix()
		}
	}
	// and never beyond the oldest queued round
	if ms, ok, _ := s.q.EarliestMs(ctx); ok && next > ms/1000 {
		next = ms / 1000
	}
	if len(all) == 0 {
		return nil, next, nil
	}

	pending, err := s.q.Stale(ctx, time.Now().UnixMilli(), scanBatch)
	if err != nil {
		return nil, cursor, fmt.Errorf("scan the queue: %w", err)
	}
	playerOf := make(map[string]string, len(pending)) // round -> player
	for _, p := range pending {
		playerOf[p.BetNo] = p.PlayerID
	}

	byRound := map[string]int{}
	var rounds []sweep.Round
	for _, o := range all {
		if o.Status != "complete" {
			continue
		}
		player, ok := playerOf[o.Round]
		if !ok {
			continue
		}
		bet := money.ToMinor(o.Bet)
		// a win can be negative for a live-game loss: that is a 0 gross win
		winGross := max(o.Win, 0)
		win := money.ToMinor(winGross)
		outcome := sweep.Won
		if win == 0 {
			outcome = sweep.Lost
		}
		gk := WalletCode
		if cached, _ := s.orders.LastByRoundID(ctx, player, o.Round); cached != nil && cached.GameKey != "" {
			gk = cached.GameKey
		}
		round := sweep.Round{
			PlayerID: player, RoundNo: o.Round, GameKey: gk,
			Items: []sweep.Item{{BetNo: o.Round, Outcome: outcome, Bet: money.ToYuan(bet), Credit: money.ToYuan(win), After: s.after(player, o.Round, outcome)}},
		}
		logx.WithContext(ctx).Infof("[sweep|cq9] order/view hit a queued round: player=%s round=%s bet=%.4f win=%.4f", player, o.Round, o.Bet, winGross)
		// the same round twice in the view: the later one wins (the legacy code kept a map)
		if i, dup := byRound[o.Round]; dup {
			rounds[i] = round
		} else {
			byRound[o.Round] = len(rounds)
			rounds = append(rounds, round)
		}
	}
	return rounds, next, nil
}

// after updates the cached order of the round (the one the callbacks recorded it under, by order id).
func (s *Source) after(player, round string, outcome sweep.Outcome) func(context.Context, sweep.Item, *walletflow.Balance) {
	return func(ctx context.Context, _ sweep.Item, bal *walletflow.Balance) {
		o, err := s.orders.LastByOrderID(ctx, player, round)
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
		// the cached record is found by order id (the round), and is rewritten under its own transaction id (the mtcode)
		if err := s.orders.UpdateStatus(ctx, player, o.TransId, status, bal.Minor); err != nil {
			logx.WithContext(ctx).Errorf("[sweep|cq9|u=%s|k=%s] updating the cached order failed (ignored): %v", player, round, err)
		}
	}
}

// orderView fetches one page of GET /gameboy/order/view.
func (s *Source) orderView(ctx context.Context, cfg Config, start, end string, page int) (*orderViewRsp, error) {
	params := url.Values{}
	params.Set("starttime", start)
	params.Set("endtime", end)
	params.Set("page", strconv.Itoa(page))
	params.Set("pagesize", strconv.Itoa(pageSize))
	reqURL := fmt.Sprintf("%s/gameboy/order/view?%s", strings.TrimRight(cfg.ApiURL, "/"), params.Encode())
	status, raw, err := call.Do(ctx, s.http, "GET", reqURL, nil, map[string]string{
		"Authorization": cfg.OperatorToken,
		"Content-Type":  "application/x-www-form-urlencoded",
	})
	if err != nil {
		return nil, fmt.Errorf("GET /gameboy/order/view page=%d: %w", page, err)
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("GET /gameboy/order/view page=%d: http status %d", page, status)
	}
	var rsp orderViewRsp
	if err := json.Unmarshal(raw, &rsp); err != nil {
		return nil, fmt.Errorf("parse the order list page=%d: %w", page, err)
	}
	if rsp.Status.Code != "0" {
		return nil, fmt.Errorf("order/view failed code=%s msg=%s", rsp.Status.Code, rsp.Status.Message)
	}
	return &rsp, nil
}
