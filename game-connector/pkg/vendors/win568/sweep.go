package win568

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// A bet whose Settle or Cancel callback never came is reconciled against 568Win's "Get Bet List By Modify Date" report. Deduct
// queues the bet under its bet key (wallet:win568:settle:pending, the legacy key); Settle and Cancel take it out.
const (
	// SweepInterval is 568Win's own recommended poll cadence.
	SweepInterval = 10 * time.Minute
	// SweepOverlap is the 2 minute overlap the spec's non-overlapping-window guidance asks for.
	SweepOverlap = 120 * time.Second

	// QueueName is the name of the queue (wallet:<name>:settle:pending).
	QueueName = "win568"

	// reportTimeLayout has no milliseconds and no "Z": either makes StartDate / EndDate fail.
	reportTimeLayout = "2006-01-02T15:04:05"
)

// BetOrders finds the bet order a callback recorded (the game key the wallet knows the bet by).
type BetOrders interface {
	ByTransID(ctx context.Context, username, transID string) (*orders.Info, error)
}

type Source struct {
	cfg    *vendorcfg.Store
	q      *sweep.Queue
	http   call.HTTPDoer
	orders BetOrders
	now    func() time.Time
}

func NewSource(cfg *vendorcfg.Store, h call.HTTPDoer, q *sweep.Queue, o BetOrders) *Source {
	return &Source{cfg: cfg, http: h, q: q, orders: o, now: time.Now}
}

func (s *Source) Name() string    { return QueueName }
func (s *Source) VenCode() string { return Code }

type betListReq struct {
	CompanyKey string `json:"companyKey"`
	ServerID   string `json:"serverId"`
	Username   string `json:"username"`
	Portfolio  string `json:"portfolio"`
	StartDate  string `json:"startDate"`
	EndDate    string `json:"endDate"`
}

type betListItem struct {
	RefNo      string  `json:"refNo"`
	Username   string  `json:"username"`
	Stake      float64 `json:"stake"`
	WinLost    float64 `json:"winLost"`
	Turnover   float64 `json:"turnover"`
	Status     string  `json:"status"`
	ModifyDate string  `json:"modifyDate"`
}

type betListRsp struct {
	Result   []betListItem `json:"result"`
	ServerID string        `json:"serverId"`
	Error    struct {
		ID  int    `json:"id"`
		Msg string `json:"msg"`
	} `json:"error"`
}

// Fetch polls the report for bets modified since cursor, across the configured portfolios.
//
// ponytail: the report groups by refNo (the TransferCode) only, not TransactionId, so a ProductType 9 TransferCode with several
// bets is looked up here under its bare TransferCode. The callbacks, which do carry TransactionId, cover that case; this source
// only has to catch it if that callback was lost too.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	cfg, err := vendorcfg.Load[Config](ctx, s.cfg, Code)
	if err != nil {
		return nil, cursor, err
	}
	if cfg.APIBaseURL == "" || cfg.CompanyKey == "" || cfg.ServerID == "" || cfg.Agent == "" {
		return nil, cursor, errors.New("win568: not configured")
	}
	portfolios := cfg.Portfolios
	if len(portfolios) == 0 {
		portfolios = []string{"SeamlessGame", "Casino"}
	}
	start := time.Unix(cursor, 0).UTC().Format(reportTimeLayout)
	end := s.now().UTC().Format(reportTimeLayout)

	byKey := map[string]int{}
	var rounds []sweep.Round
	next := cursor
	for _, portfolio := range portfolios {
		items, err := s.betList(ctx, cfg, portfolio, start, end)
		if err != nil {
			return nil, cursor, fmt.Errorf("win568: fetch bet list (%s): %w", portfolio, err)
		}
		for _, it := range items {
			if modAt, err := time.Parse(reportTimeLayout, strings.TrimSuffix(it.ModifyDate, "Z")); err == nil && modAt.Unix() > next {
				next = modAt.Unix()
			}
			// only a queued bet is worth a lookup of its cached order (the report lists every bet the agent touched)
			if queued, err := s.q.Queued(ctx, it.Username, []string{it.RefNo}); err != nil || !queued[it.RefNo] {
				continue
			}
			// the report has no game code: the Deduct callback cached one on the bet's own order, under the same key
			bet, _ := s.orders.ByTransID(ctx, it.Username, it.RefNo)
			if bet == nil {
				logx.WithContext(ctx).Infof("[sweep|win568|u=%s|k=%s] no cached bet for the report row, skipped", it.Username, it.RefNo)
				continue
			}
			void := strings.EqualFold(it.Status, "void") || strings.EqualFold(it.Status, "cancel")
			item := sweep.Item{BetNo: it.RefNo, Bet: it.Stake, Credit: it.WinLost, Outcome: sweep.Lost, Cancel: void}
			if void {
				item.Outcome = sweep.Refund
			} else if it.WinLost > 0 {
				item.Outcome = sweep.Won
			}
			if it.Turnover != 0 {
				turnover := it.Turnover
				item.SettleValid = &turnover
			}
			key := it.Username + "|" + it.RefNo
			if i, ok := byKey[key]; ok {
				rounds[i].Items = append(rounds[i].Items, item)
				continue
			}
			byKey[key] = len(rounds)
			rounds = append(rounds, sweep.Round{PlayerID: it.Username, RoundNo: it.RefNo, GameKey: bet.GameKey, Items: []sweep.Item{item}})
		}
	}
	return rounds, next, nil
}

func (s *Source) betList(ctx context.Context, cfg Config, portfolio, start, end string) ([]betListItem, error) {
	body, err := json.Marshal(betListReq{CompanyKey: cfg.CompanyKey, ServerID: cfg.ServerID, Username: cfg.Agent, Portfolio: portfolio, StartDate: start, EndDate: end})
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(cfg.APIBaseURL, "/") + "/web-root/restricted/report/get-bet-list-by-modify-date.aspx"
	status, raw, err := call.PostJSON(ctx, s.http, url, body, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("http status %d", status)
	}
	var rsp betListRsp
	if err := json.Unmarshal(raw, &rsp); err != nil {
		return nil, fmt.Errorf("parse response: %w body=%s", err, raw)
	}
	if rsp.Error.ID != 0 {
		return nil, fmt.Errorf("api error id=%d msg=%s", rsp.Error.ID, rsp.Error.Msg)
	}
	return rsp.Result, nil
}
