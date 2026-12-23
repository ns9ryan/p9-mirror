package atg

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
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// ATG's /settlement callback carries no valid turnover. After a settle the callback queues the bet; this
// source reads ATG's /transaction report, and the sweeper confirms each queued bet's valid amount.
const (
	// SweepInterval: ATG allows one /transaction call per 3 seconds; one minute leaves a wide margin.
	SweepInterval = time.Minute
	txnWindow     = 5 * time.Minute // /transaction takes at most 5 minutes per call
	txnLag        = 30 * time.Second
	minWindow     = time.Second

	// The legacy Redis keys, so the old and new gateway share the queue.
	PendingKey = "wallet:atg:vb_pending"
	CursorKey  = "wallet:atg:txn:cursor"
)

var atgTZ = time.FixedZone("GMT+8", 8*3600)

// Source reads the settled bets of ATG's /transaction report.
type Source struct {
	cfg  *vendorcfg.Store
	http call.HTTPDoer
	now  func() time.Time
}

func NewSource(cfg *vendorcfg.Store, h call.HTTPDoer) *Source {
	return &Source{cfg: cfg, http: h, now: time.Now}
}

func (s *Source) Name() string    { return "atg" }
func (s *Source) VenCode() string { return Code }

type txnRow struct {
	MemberName string          `json:"membername"`
	BettingID  string          `json:"bettingid"`
	GameCode   string          `json:"gamecode"`
	ValidBet   json.RawMessage `json:"validbet"`
	TotalStake json.RawMessage `json:"totalstake"`
}

// Fetch asks for one window after cursor, stopping txnLag short of now so ATG has finished its rows. The next
// tick continues from where this one ended.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	horizon := s.now().Add(-txnLag)
	start := time.Unix(cursor, 0)
	if !start.Before(horizon) {
		return nil, cursor, nil
	}
	end := start.Add(txnWindow)
	if end.After(horizon) {
		end = horizon
	}
	if end.Sub(start) < minWindow { // a zero-width window would only repeat itself
		return nil, cursor, nil
	}
	rows, err := s.transactions(ctx, start, end)
	if err != nil {
		return nil, cursor, err
	}
	rounds := make([]sweep.Round, 0, len(rows))
	for _, r := range rows {
		if r.BettingID == "" || r.MemberName == "" {
			continue
		}
		valid, stake := flexFloat(r.ValidBet), flexFloat(r.TotalStake)
		rounds = append(rounds, sweep.Round{
			PlayerID: r.MemberName, RoundNo: r.BettingID, GameKey: r.GameCode,
			Items: []sweep.Item{{BetNo: r.BettingID, Outcome: sweep.Won, Bet: stake, Valid: &valid, ValidOnly: true}},
		})
	}
	return rounds, end.Unix(), nil
}

func (s *Source) transactions(ctx context.Context, start, end time.Time) ([]txnRow, error) {
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.APIBaseURL == "" {
		return nil, fmt.Errorf("atg: api_base_url is not configured")
	}
	form := url.Values{
		"Operator": {cfg.Operator}, "Key": {cfg.APIKey}, "Type": {"settledate"},
		"SDate": {start.In(atgTZ).Format("2006-01-02 15:04:05")}, "EDate": {end.In(atgTZ).Format("2006-01-02 15:04:05")},
	}
	_, body, err := call.Do(ctx, s.http, "POST", strings.TrimRight(cfg.APIBaseURL, "/")+"/transaction", []byte(form.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return nil, fmt.Errorf("atg: /transaction: %w", err)
	}
	t := strings.TrimSpace(string(body))
	switch {
	case t == "" || t == "[]":
		return nil, nil
	case strings.HasPrefix(t, "{"): // success is an array; an object is an error
		logx.WithContext(ctx).Errorf("atg: /transaction answered %s", t)
		return nil, fmt.Errorf("atg: /transaction error body=%s", t)
	}
	var rows []txnRow
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("atg: parse /transaction: %w", err)
	}
	return rows, nil
}

// flexFloat reads a number that ATG sends either as a JSON number or as a string.
func flexFloat(raw json.RawMessage) float64 {
	if len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return v
	}
	var f float64
	_ = json.Unmarshal(raw, &f)
	return f
}
