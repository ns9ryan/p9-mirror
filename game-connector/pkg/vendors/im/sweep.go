package im

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// The IM sweeper polls Report/GetBetLog for IM ESports (ProductWallet 401), the only product the bet log covers, and settles or cancels
// the bets IM shows settled or cancelled that the gateway still holds open (a lost SettleBet or Refund callback). The ESports bets the
// PlaceBet callback queued are on wallet:im:settle:pending, under the player's account name and the bet id.
const (
	// SweepInterval is the tick: GetBetLog refuses a repeat of a query within a minute (error 579).
	SweepInterval = 5 * time.Minute

	getBetLogPath  = "/Report/GetBetLog"
	esProductWallt = 401 // IM ESports
	// dateFilterLastUpdated is DateFilterType 3 (ESports only): StartDate and EndDate are then a last-updated window of at most 24 hours.
	dateFilterLastUpdated = 3
	betLogTimeLayout      = "2006-01-02 15.04.05"        // the request format (dot-separated time)
	betLogRespLayout      = "2006-01-02 15:04:05 -07:00" // the response format
	maxWindow             = 24 * time.Hour
	maxPages              = 50

	// staleAfter: GetBetLog data lags up to 5 minutes and IM retries lost callbacks itself, so only bets waiting longer than this are touched.
	staleAfter    = 6 * time.Minute
	cursorOverlap = int64(120) // each poll re-scans two minutes
	bootstrap     = time.Hour  // the first run looks back an hour
	scanBatch     = 1000
	// SweepMaxAge is how long a bet may stay pending before it is abandoned.
	SweepMaxAge = 24 * time.Hour
)

type betLogReq struct {
	MerchantCode   string `json:"MerchantCode"`
	StartDate      string `json:"StartDate"`
	EndDate        string `json:"EndDate"`
	Page           int    `json:"Page"`
	ProductWallet  int    `json:"ProductWallet"`
	DateFilterType int    `json:"DateFilterType"`
	Language       string `json:"Language"`
}

// BetLogRow is the part of a Report/GetBetLog IM-ESports row the sweeper needs. The live 401 answer quotes its numbers ("10.000000") and
// has no PayoutAmount: the payout to credit is StakeAmount + WinLoss (WinLoss is the net, minus the stake on a full loss).
type BetLogRow struct {
	BetId           string  `json:"BetId"`
	PlayerId        string  `json:"PlayerId"`
	StakeAmount     float64 `json:"StakeAmount,string"`
	WinLoss         float64 `json:"WinLoss,string"`
	IsSettled       string  `json:"IsSettled"`
	IsCancelled     string  `json:"IsCancelled"`
	LastUpdatedDate string  `json:"LastUpdatedDate"`
}

func (r BetLogRow) settled() bool   { return r.IsSettled == "1" }
func (r BetLogRow) cancelled() bool { return r.IsCancelled == "1" }

// payout is the total to return to the player on a settle: the stake back plus the net WinLoss.
func (r BetLogRow) payout() float64 { return r.StakeAmount + r.WinLoss }

func (r BetLogRow) lastUpdatedUnix() int64 {
	if t, err := time.Parse(betLogRespLayout, strings.TrimSpace(r.LastUpdatedDate)); err == nil {
		return t.Unix()
	}
	return 0
}

type betLogRsp struct {
	Code       string      `json:"Code"`
	Message    string      `json:"Message"`
	Result     []BetLogRow `json:"Result"`
	Pagination struct {
		CurrentPage int `json:"CurrentPage"`
		TotalPage   int `json:"TotalPage"`
	} `json:"Pagination"`
}

// BetOrders finds the order a bet left. *orders.Store implements it.
type BetOrders interface {
	LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
}

// Source is the sweep.Source of IM.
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

func (s *Source) Name() string    { return "im" }
func (s *Source) VenCode() string { return Code }

// Fetch asks GetBetLog for what changed since the cursor and returns the queued bets it shows settled or cancelled. With nothing
// queued, or no usable configuration, there is nothing to ask.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, cursor, err
	}
	if cfg.BaseAPIURL == "" || cfg.MerchantCode == "" || cfg.KeyId == "" || cfg.PrivateKey == "" {
		return nil, cursor, nil
	}
	pending, err := s.q.Stale(ctx, s.now().UnixMilli(), scanBatch)
	if err != nil {
		return nil, cursor, fmt.Errorf("scan the pending queue: %w", err)
	}
	if len(pending) == 0 {
		return nil, cursor, nil
	}
	if cursor == 0 {
		cursor = s.now().Add(-bootstrap).Unix()
	}
	rows, newest, err := s.betLog(ctx, cfg, cursor)
	if err != nil {
		return nil, cursor, err
	}
	byBet := make(map[string]*BetLogRow, len(rows))
	for i := range rows {
		byBet[rows[i].BetId] = &rows[i]
	}

	cutoff := s.now().UnixMilli() - staleAfter.Milliseconds()
	var rounds []sweep.Round
	for _, pb := range pending {
		if pb.EnqueuedAtMs > cutoff {
			continue // still fresh: the real-time callback gets its try first
		}
		row := byBet[pb.BetNo]
		if row == nil || (!row.settled() && !row.cancelled()) {
			continue // not in the window, or still open at IM
		}
		bet, _ := s.orders.LastByOrderID(ctx, pb.PlayerID, row.BetId)
		if bet == nil {
			logx.WithContext(ctx).Infof("[sweep|im|u=%s|k=%s] no cached bet, dequeued", pb.PlayerID, row.BetId)
			_ = s.q.Dequeue(ctx, pb.PlayerID, pb.BetNo)
			continue
		}
		stake := money.ToYuan(bet.Amount)
		item := sweep.Item{BetNo: pb.BetNo, OrderKey: bet.TransId, Bet: stake}
		if row.cancelled() {
			item.Cancel = true
		} else {
			item.Credit = row.payout() // GetBetLog (401) has no PayoutAmount: the stake plus the net WinLoss (0 on a full loss)
			item.Outcome = sweep.Lost
			if item.Credit > 0 {
				item.Outcome = sweep.Won
			}
		}
		rounds = append(rounds, sweep.Round{PlayerID: pb.PlayerID, RoundNo: bet.RoundID, GameKey: bet.GameKey, Items: []sweep.Item{item}})
	}

	next := cursor
	if newest > 0 {
		next = max(newest-cursorOverlap, cursor)
	}
	return rounds, next, nil
}

// betLog pulls every page of the ESports bet log last updated in the window that starts at sinceUnix (capped at 24 hours), and returns
// the rows with the newest last-updated time seen (0 for none). "No data found" (558) is not an error.
func (s *Source) betLog(ctx context.Context, cfg Config, sinceUnix int64) ([]BetLogRow, int64, error) {
	start := time.Unix(sinceUnix, 0)
	end := s.now()
	if end.Sub(start) > maxWindow {
		end = start.Add(maxWindow)
	}
	reportBase := cfg.ReportAPIURL
	if reportBase == "" {
		reportBase = cfg.BaseAPIURL
	}
	apiURL := strings.TrimRight(reportBase, "/") + getBetLogPath

	var all []BetLogRow
	var newest int64
	for page := 1; page <= maxPages; page++ {
		body, _ := json.Marshal(betLogReq{
			MerchantCode: cfg.MerchantCode, ProductWallet: esProductWallt, DateFilterType: dateFilterLastUpdated,
			StartDate: start.Format(betLogTimeLayout), EndDate: end.Format(betLogTimeLayout), Page: page, Language: "EN",
		})
		headers, err := SignedHeaders(getBetLogPath, cfg, body)
		if err != nil {
			return nil, 0, err
		}
		_, raw, err := call.PostJSON(ctx, s.http, apiURL, body, headers)
		if err != nil {
			return nil, 0, fmt.Errorf("im: GetBetLog page %d: %w", page, err)
		}
		var r betLogRsp
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, 0, fmt.Errorf("im: parse GetBetLog response: %w body=%s", err, string(raw))
		}
		if r.Code == "558" { // no data found
			break
		}
		if r.Code != "0" {
			return nil, 0, fmt.Errorf("im: GetBetLog failed code=%s msg=%s", r.Code, r.Message)
		}
		for i := range r.Result {
			if u := r.Result[i].lastUpdatedUnix(); u > newest {
				newest = u
			}
		}
		all = append(all, r.Result...)
		if r.Pagination.TotalPage <= page {
			break
		}
	}
	logx.WithContext(ctx).Infof("[sweep|im] GetBetLog window=[%s,%s] rows=%d newest=%d", start.Format(betLogTimeLayout), end.Format(betLogTimeLayout), len(all), newest)
	return all, newest, nil
}
