package bng

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// BNG retries a settlement itself, so the sweeper only looks at rounds that stayed queued for StaleAfter. It asks the Operator API
// (transaction/list) for the last LookBack, adds up the COMMIT (and subtracts the ROLLBACK) bets and wins per player and round, and
// settles the queued rounds that the report says are finished. The queue is wallet:bng:settle:pending (the legacy key): a round is
// queued when its first bet opens it and leaves when the callback settles it.
const (
	// SweepInterval is how often the sweeper looks.
	SweepInterval = 15 * time.Minute
	StaleAfter    = 5 * time.Minute
	// LookBack is the window of transaction/list.
	LookBack  = 6 * time.Hour
	scanBatch = 1000

	// QueueName is the name of the queue (wallet:<name>:settle:pending).
	QueueName = "bng"
)

// BetOrders finds the bet order a callback recorded (the game key the wallet knows the round by).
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

func (s *Source) Name() string    { return QueueName }
func (s *Source) VenCode() string { return Code }

// txn is one row of transaction/list.
type txn struct {
	TransactionID string  `json:"transaction_id"`
	Type          string  `json:"type"`   // COMMIT | ROLLBACK
	Status        string  `json:"status"` // OK | NEW | LOCKED | EXCEED
	PlayerID      string  `json:"player_id"`
	Currency      string  `json:"currency"`
	RoundID       int64   `json:"round_id"`
	RoundFinished bool    `json:"round_finished"`
	Bet           *string `json:"bet"`
	Win           *string `json:"win"`
	GameID        string  `json:"game_id"`
}

type roundAgg struct {
	bet, win float64
	gameID   string
	finished bool
}

// Fetch returns the queued, stale rounds the report says are finished. The cursor means nothing here and is returned as it came.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	pending, err := s.q.Stale(ctx, s.now().Add(-StaleAfter).UnixMilli(), scanBatch)
	if err != nil {
		return nil, cursor, err
	}
	if len(pending) == 0 {
		return nil, cursor, nil
	}
	start := s.now().Add(-LookBack).UTC().Format(time.RFC3339)
	end := s.now().UTC().Format(time.RFC3339)
	txns, err := s.transactionList(ctx, start, end, "OK")
	if err != nil {
		return nil, cursor, fmt.Errorf("transaction/list failed: %w", err)
	}

	// COMMIT bets and wins add up per player and round; a ROLLBACK reverses
	agg := make(map[string]*roundAgg, len(txns))
	for _, t := range txns {
		key := t.PlayerID + "|" + strconv.FormatInt(t.RoundID, 10)
		a := agg[key]
		if a == nil {
			a = &roundAgg{gameID: t.GameID}
			agg[key] = a
		}
		sign := 1.0
		if strings.EqualFold(t.Type, "ROLLBACK") {
			sign = -1.0
		}
		a.bet += sign * dec(t.Bet)
		a.win += sign * dec(t.Win)
		if t.RoundFinished {
			a.finished = true
		}
	}

	var rounds []sweep.Round
	for _, pb := range pending { // BetNo holds the round id
		a := agg[pb.PlayerID+"|"+pb.BetNo]
		if a == nil || !a.finished {
			continue
		}
		bet, _ := s.orders.ByTransID(ctx, pb.PlayerID, pb.BetNo)
		if bet == nil {
			continue
		}
		gameKey := bet.GameKey
		if gameKey == "" {
			gameKey = a.gameID
		}
		stake := a.bet
		outcome := sweep.Lost
		if a.win > 0 {
			outcome = sweep.Won
		}
		rounds = append(rounds, sweep.Round{
			PlayerID: pb.PlayerID, RoundNo: pb.BetNo, GameKey: gameKey,
			Items: []sweep.Item{{BetNo: pb.BetNo, Outcome: outcome, Bet: a.bet, Credit: a.win, Valid: &stake}},
		})
	}
	return rounds, cursor, nil
}

// transactionList pages the Operator API's transaction/list/ for [start, end] with the status, following fetch_state to the end.
func (s *Source) transactionList(ctx context.Context, start, end, status string) ([]txn, error) {
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.PlatformServerURL == "" || cfg.ProjectName == "" || cfg.APIToken == "" {
		return nil, errors.New("bng: platform_server_url/project_name/api_token not configured")
	}
	var all []txn
	fetchState := ""
	for page := 0; page < 5000; page++ {
		body := map[string]any{"start_date": start, "end_date": end, "status": status, "fetch_size": 5000}
		if fetchState != "" {
			body["fetch_state"] = fetchState
		}
		raw, err := s.operatorPost(ctx, cfg, "transaction/list", body)
		if err != nil {
			return nil, err
		}
		var env struct {
			FetchState string          `json:"fetch_state"`
			Items      json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, fmt.Errorf("bng: parse transaction/list: %w body=%s", err, raw)
		}
		var items []txn
		if err := json.Unmarshal(env.Items, &items); err != nil {
			return nil, fmt.Errorf("bng: parse transaction/list items: %w", err)
		}
		all = append(all, items...)
		if env.FetchState == "" || env.FetchState == fetchState || len(items) == 0 {
			break
		}
		fetchState = env.FetchState
	}
	return all, nil
}

// operatorPost calls one Operator API method ({base}/{project}/api/v1/{path}/), putting api_token in the body and, when
// operator_sign_key is set, the Security-Hash header.
func (s *Source) operatorPost(ctx context.Context, cfg Config, path string, body map[string]any) ([]byte, error) {
	body["api_token"] = cfg.APIToken
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"Accept": "application/json", "Content-Type": "application/json"}
	if cfg.OperatorSignKey != "" {
		m := hmac.New(sha256.New, []byte(cfg.OperatorSignKey))
		m.Write(raw)
		headers["Security-Hash"] = hex.EncodeToString(m.Sum(nil))
	}
	url := fmt.Sprintf("%s/%s/api/v1/%s/", strings.TrimRight(cfg.PlatformServerURL, "/"), cfg.ProjectName, strings.Trim(path, "/"))
	status, resp, err := call.PostJSON(ctx, s.http, url, raw, headers)
	if err != nil {
		return nil, fmt.Errorf("bng: operator %s: %w", path, err)
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("bng: operator %s: http status %d", path, status)
	}
	logx.WithContext(ctx).Infof("[sweep|bng] operator %s answered %d bytes", path, len(resp))
	return resp, nil
}

func dec(p *string) float64 {
	if p == nil {
		return 0
	}
	f, _ := strconv.ParseFloat(strings.TrimSpace(*p), 64)
	return f
}
