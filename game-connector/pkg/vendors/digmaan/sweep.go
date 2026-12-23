package digmaan

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// Digmaan settles a ticket on its own side, and the settlement is not called back: the bet callback queues the ticket
// (wallet:digmaan:settle:pending, the legacy key), and the cancel_bet callback takes it out. This source reads the processed tickets
// of the last window (get_cockfight_processed_ticket_2) and the runner settles the queued tickets that show up there: WIN and LOSE are
// paid, REFUND / CANCEL / VOID give the stake back.
const (
	// SweepInterval is just over a minute: the report allows about one call a minute (code 61.00a is the rate limit).
	SweepInterval = 65 * time.Second
	// SweepOverlap steps the cursor back, so a ticket processed late on Digmaan's side is seen again.
	SweepOverlap = 120 * time.Second

	// QueueName is the name of the queue (wallet:<name>:settle:pending).
	QueueName = "digmaan"

	processedTicketPath = "/get_cockfight_processed_ticket_2.aspx"
	maxWindow           = 30 * time.Minute
	gmt8OffsetSec       = 8 * 60 * 60
)

// SweepOrders finds the orders a callback recorded.
type SweepOrders interface {
	ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
	LastByOrderID(ctx context.Context, username, orderID string) (*orders.Info, error)
}

type Source struct {
	cfg    *vendorcfg.Store
	http   call.HTTPDoer
	q      *sweep.Queue
	state  *State
	orders SweepOrders
	now    func() time.Time
}

func NewSource(cfg *vendorcfg.Store, h call.HTTPDoer, q *sweep.Queue, st *State, o SweepOrders) *Source {
	return &Source{cfg: cfg, http: h, q: q, state: st, orders: o, now: time.Now}
}

func (s *Source) Name() string    { return QueueName }
func (s *Source) VenCode() string { return Code }

type processedTicketXML struct {
	XMLName      xml.Name `xml:"get_cockfight_processed_ticket"`
	StatusCode   string   `xml:"status_code"`
	StatusText   string   `xml:"status_text"`
	TotalRecords int      `xml:"total_records"`
	Data         string   `xml:"data"`
}

type processedRecord struct {
	ticketID       string
	loginID        string
	roundNo        string
	stakeMoney     float64
	payout         float64
	winloss        float64
	status         string
	processedAtSec int64
}

// Fetch asks for the processed tickets of [cursor, now] (at most 30 minutes) and returns the queued ones as rounds. The cursor is
// the latest processing time seen, and never below the end of the window. Unlike the sweepers of other vendors it is not held back to
// the oldest queued ticket: the report filters by processing time, not by the time a bet was queued, and holding the cursor there
// would trap the 30 minute window before a settlement is done and miss payouts for good.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	gmt8 := time.FixedZone("GMT+8", gmt8OffsetSec)
	start := time.Unix(cursor, 0).In(gmt8)
	end := s.now().In(gmt8)
	if end.Sub(start) > maxWindow {
		end = start.Add(maxWindow)
	}
	if !end.After(start) {
		return nil, cursor, nil
	}
	records, err := s.processedTickets(ctx, start.Format("2006-01-02 15:04"), end.Format("2006-01-02 15:04"))
	if err != nil {
		return nil, cursor, err
	}

	next := cursor
	byKey := map[string]int{}
	var rounds []sweep.Round
	for _, rec := range records {
		next = max(next, rec.processedAtSec)
		queued, err := s.q.Queued(ctx, rec.loginID, []string{rec.ticketID})
		if err != nil {
			logx.WithContext(ctx).Infof("digmaan: pending check failed ticket=%s: %v", rec.ticketID, err)
			continue
		}
		if !queued[rec.ticketID] {
			continue
		}
		item, ok := s.item(ctx, rec)
		if !ok {
			continue
		}
		gk := s.gameKey(ctx, rec.loginID, rec.ticketID)
		if gk == "" {
			logx.WithContext(ctx).Errorf("[sweep|digmaan|u=%s|k=%s] cannot settle, no game_ven_key: ticket=%s", rec.loginID, rec.ticketID, rec.ticketID)
			continue
		}
		key := rec.loginID + "|" + rec.ticketID
		if i, ok := byKey[key]; ok {
			rounds[i].Items = append(rounds[i].Items, item)
			continue
		}
		byKey[key] = len(rounds)
		rounds = append(rounds, sweep.Round{PlayerID: rec.loginID, RoundNo: rec.roundNo, GameKey: gk, Items: []sweep.Item{item}})
	}
	return rounds, max(next, end.Unix()), nil
}

// item turns a processed ticket into what the runner does with it; false for a status it does not know.
func (s *Source) item(ctx context.Context, rec processedRecord) (sweep.Item, bool) {
	switch rec.status {
	case "WIN", "LOSE":
		payout := rec.payout
		outcome := sweep.Won
		if rec.status == "LOSE" {
			payout, outcome = 0, sweep.Lost
		}
		it := sweep.Item{BetNo: rec.ticketID, Outcome: outcome, Bet: rec.stakeMoney, Credit: payout}
		// Digmaan has no separate valid-bet field (spec v2.7.3): for WIN and LOSE the stake is the platform's valid amount
		if rec.stakeMoney > 0 {
			stake := rec.stakeMoney
			it.Valid = &stake
		}
		return it, true
	case "REFUND", "CANCEL", "VOID":
		refund := rec.stakeMoney
		if refund <= 0 {
			if orig, _ := s.orders.ByTransID(ctx, rec.loginID, rec.ticketID); orig != nil {
				refund = money.ToYuan(orig.Amount)
			}
		}
		return sweep.Item{BetNo: rec.ticketID, Outcome: sweep.Refund, Bet: refund, Cancel: true}, true
	}
	logx.WithContext(ctx).Infof("[sweep|digmaan|u=%s|k=%s] unknown settlement status, skipped: ticket=%s status=%s", rec.loginID, rec.ticketID, rec.ticketID, rec.status)
	return sweep.Item{}, false
}

// gameKey is the game the wallet knows the ticket by: the bet order's, else the game the player launched.
func (s *Source) gameKey(ctx context.Context, login, ticket string) string {
	if o, _ := s.orders.ByTransID(ctx, login, ticket); o != nil && o.GameKey != "" {
		return o.GameKey
	}
	if o, _ := s.orders.LastByOrderID(ctx, login, ticket); o != nil && o.GameKey != "" {
		return o.GameKey
	}
	return s.state.PlayerGame(ctx, login)
}

func (s *Source) processedTickets(ctx context.Context, startStr, endStr string) ([]processedRecord, error) {
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.ApiURL == "" || cfg.ApiKey == "" || cfg.AgentCode == "" {
		return nil, errors.New("digmaan: api credentials not configured")
	}
	form := url.Values{}
	form.Set("api_key", cfg.ApiKey)
	form.Set("agent_code", cfg.AgentCode)
	form.Set("start_datetime", startStr)
	form.Set("end_datetime", endStr)
	status, body, err := call.Do(ctx, s.http, "POST", strings.TrimRight(cfg.ApiURL, "/")+processedTicketPath, []byte(form.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return nil, fmt.Errorf("digmaan: processed ticket request failed: %v", err)
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("digmaan: processed ticket request failed: http status %d", status)
	}
	var rsp processedTicketXML
	if err := xml.Unmarshal(body, &rsp); err != nil {
		return nil, fmt.Errorf("digmaan: parse processed ticket xml failed: %v body=%s", err, truncate(string(body), 500))
	}
	if rsp.StatusCode == "61.00a" {
		return nil, fmt.Errorf("digmaan: rate limited (61.00a): %s", rsp.StatusText)
	}
	if rsp.StatusCode != "00" {
		return nil, fmt.Errorf("digmaan: processed ticket error code=%s text=%s", rsp.StatusCode, rsp.StatusText)
	}
	return parseProcessedData(rsp.Data), nil
}

// parseProcessedData reads the data field: rows split by "|", columns by ",". The columns used are the ticket id (0), the login id (1),
// the match no (4) and fight no (7), the stake (18), the status (23), the win/loss (24), the payout (26) and the processing time (29).
func parseProcessedData(data string) []processedRecord {
	data = strings.TrimSpace(data)
	if data == "" {
		return nil
	}
	rows := strings.Split(data, "|")
	out := make([]processedRecord, 0, len(rows))
	for _, row := range rows {
		row = strings.TrimSpace(row)
		if row == "" {
			continue
		}
		cols := strings.Split(row, ",")
		if len(cols) < 24 {
			logx.Infof("digmaan: processed ticket row too short (%d cols): %q", len(cols), truncate(row, 120))
			continue
		}
		rec := processedRecord{
			ticketID: strings.TrimSpace(cols[0]),
			loginID:  strings.TrimSpace(cols[1]),
			status:   strings.ToUpper(strings.TrimSpace(cols[23])),
		}
		if rec.ticketID == "" || rec.loginID == "" {
			continue
		}
		matchNo, fightNo := "", ""
		if len(cols) > 4 {
			matchNo = strings.TrimSpace(cols[4])
		}
		if len(cols) > 7 {
			fightNo = strings.TrimSpace(cols[7])
		}
		if matchNo != "" {
			rec.roundNo = fmt.Sprintf("%s|%s", matchNo, fightNo)
		} else {
			rec.roundNo = rec.ticketID
		}
		if len(cols) > 18 {
			rec.stakeMoney, _ = strconv.ParseFloat(strings.TrimSpace(cols[18]), 64)
		}
		if len(cols) > 24 {
			rec.winloss, _ = strconv.ParseFloat(strings.TrimSpace(cols[24]), 64)
		}
		if len(cols) > 26 {
			rec.payout, _ = strconv.ParseFloat(strings.TrimSpace(cols[26]), 64)
		}
		if len(cols) > 29 {
			if t, err := time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(cols[29]), time.FixedZone("GMT+8", gmt8OffsetSec)); err == nil {
				rec.processedAtSec = t.Unix()
			}
		}
		out = append(out, rec)
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
