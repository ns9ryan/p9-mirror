package btgaming

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"
)

// A `start` queues the bet; the `end` callback settles and dequeues it. If BTgaming never sends `end`, this
// source reads its settled-bet history (get_game_histories) and the sweeper settles the bet from it.
const (
	SweepInterval = 10 * time.Minute
	// SweepOverlap re-reads two minutes of history each poll; the queue check makes a repeat harmless.
	SweepOverlap = 2 * time.Minute
	// freshGrace gives BTgaming's own retry (15 s, then resends) time to land before we step in.
	freshGrace = 3 * time.Minute
	pageSize   = 2000
	maxPages   = 200
	scanBatch  = 1000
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
}

func NewSource(cfg *vendorcfg.Store, h call.HTTPDoer, q *sweep.Queue, o BetOrders) *Source {
	return &Source{cfg: cfg, http: h, q: q, orders: o, now: time.Now}
}

func (s *Source) Name() string    { return "btgaming" }
func (s *Source) VenCode() string { return Code }

type history struct {
	RoundID    string  `json:"round_id"`
	OrderID    string  `json:"order_id"`
	Bet        float64 `json:"bet"`
	Win        float64 `json:"win"`
	ValidBet   float64 `json:"valid_bet"`
	Username   string  `json:"username"`
	ResultTime string  `json:"result_time"`
}

// Fetch reads the history from cursor to the end of that day (BTgaming refuses a window across a day, in its
// own UTC-4 clock) or to now, whichever is first. It keeps only bets we are still waiting for and that are
// older than freshGrace. The cursor moves to the end of the window asked, so an empty day does not hold it back.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	from := time.Unix(cursor, 0).In(UTCMinus4)
	to := s.now().In(UTCMinus4)
	if endOfDay := time.Date(from.Year(), from.Month(), from.Day(), 23, 59, 59, 0, UTCMinus4); to.After(endOfDay) {
		to = endOfDay
	}
	if !to.After(from) {
		return nil, cursor, nil
	}
	// Bets old enough to be ours to settle. Newer ones are left for the callback.
	waiting, err := s.q.Stale(ctx, s.now().Add(-freshGrace).UnixMilli(), scanBatch)
	if err != nil {
		return nil, cursor, err
	}
	if len(waiting) == 0 {
		return nil, cursor, nil
	}
	eligible := make(map[string]bool, len(waiting))
	for _, p := range waiting {
		eligible[p.PlayerID+"|"+p.BetNo] = true
	}
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, cursor, err
	}
	if cfg.APIBaseURL == "" || cfg.AccountID == "" || cfg.SecurityCode == "" {
		return nil, cursor, fmt.Errorf("btgaming: not configured")
	}
	rows, err := s.histories(ctx, cfg, from, to)
	if err != nil {
		return nil, cursor, err
	}
	var rounds []sweep.Round
	for _, h := range rows {
		if h.OrderID == "" || !eligible[h.Username+"|"+h.OrderID] {
			continue
		}
		game := ""
		if o, _ := s.orders.ByTransID(ctx, h.Username, h.OrderID); o != nil {
			game = o.GameKey
		}
		valid := h.ValidBet
		rounds = append(rounds, sweep.Round{
			PlayerID: h.Username, RoundNo: h.RoundID, GameKey: game,
			// Win is the gross payout. Valid is set: the settle is followed by ConfirmValid, as the `end` callback does.
			Items: []sweep.Item{{BetNo: h.OrderID, Outcome: outcome(h), Bet: h.Bet, Credit: h.Win, Valid: &valid}},
		})
	}
	return rounds, to.Unix(), nil
}

func outcome(h history) sweep.Outcome {
	if h.Win > 0 {
		return sweep.Won
	}
	return sweep.Lost
}

func (s *Source) histories(ctx context.Context, cfg Config, from, to time.Time) ([]history, error) {
	lang := first(cfg.DefaultLang, "en")
	url := strings.TrimRight(cfg.APIBaseURL, "/") + "/record/get_game_histories"
	var all []history
	for page := 1; page <= maxPages; page++ {
		p := map[string]string{
			"account_id": cfg.AccountID, "datetime_from": from.Format(time.RFC3339), "datetime_to": to.Format(time.RFC3339),
			"game_type": "ALL", "lang": lang, "page": strconv.Itoa(page), "page_count": strconv.Itoa(pageSize),
		}
		p["check_code"] = CheckCode(cfg.SecurityCode, p)
		body, _ := json.Marshal(p)
		_, raw, err := call.PostJSON(ctx, s.http, url, body, map[string]string{"Accept": "application/json"})
		if err != nil {
			return nil, fmt.Errorf("btgaming: get_game_histories: %w", err)
		}
		var r struct {
			Status struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"status"`
			Data struct {
				Histories []history `json:"histories"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, fmt.Errorf("btgaming: parse get_game_histories: %w body=%s", err, raw)
		}
		switch r.Status.Code {
		case 1000:
		case 4204: // "betting record does not exist": an empty window, not an error
			return all, nil
		default:
			return nil, fmt.Errorf("btgaming: get_game_histories code=%d msg=%s", r.Status.Code, r.Status.Message)
		}
		all = append(all, r.Data.Histories...)
		if len(r.Data.Histories) < pageSize {
			break
		}
	}
	return all, nil
}
