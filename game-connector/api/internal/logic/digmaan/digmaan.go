// Package digmaan holds the logic behind Digmaan's wallet callbacks (get_balance, bet, cancel_bet) and its launch page.
//
// Every answer is HTTP 200 XML <get_balance|bet|cancel_bet> with status_code and status_text (see api/vendors/digmaan.api).
// A bet is the order named by its ticket_id; a cancel is recorded as "cancel:<ticket_id>". Digmaan does not name the
// game in its calls, so the game is the one the player launched (kept in Redis by the launch).
package digmaan

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vdm "oa.98ent.com/p9/game-connector/pkg/vendors/digmaan"

	"github.com/zeromicro/go-zero/core/logx"
)

// Digmaan status codes.
const (
	statusOK           = "00"
	statusInsufficient = "88"
	statusSuspended    = "99" // also: login id not found
	statusGeneral      = "01"
	statusAuthFailed   = "61.01"
)

type balanceXML struct {
	XMLName    xml.Name `xml:"get_balance"`
	StatusCode string   `xml:"status_code"`
	StatusText string   `xml:"status_text"`
	Balance    *float64 `xml:"balance,omitempty"`
}

type betXML struct {
	XMLName    xml.Name `xml:"bet"`
	StatusCode string   `xml:"status_code"`
	StatusText string   `xml:"status_text"`
	RefID      string   `xml:"ref_id,omitempty"`
	Balance    *float64 `xml:"balance,omitempty"`
}

type cancelXML struct {
	XMLName    xml.Name `xml:"cancel_bet"`
	StatusCode string   `xml:"status_code"`
	StatusText string   `xml:"status_text"`
}

func writeXML(v any) any {
	body, err := xml.Marshal(v)
	if err != nil {
		body = []byte(`<?xml version="1.0" ?><error><status_code>01</status_code><status_text>marshal error</status_text></error>`)
	} else {
		body = append([]byte(xml.Header), body...)
	}
	return vendorhttp.Raw{Code: http.StatusOK, ContentType: "application/xml; charset=utf-8", Body: body}
}

// BadBody is what a request that cannot be read gets.
var BadBody = writeXML(balanceXML{StatusCode: statusGeneral, StatusText: "invalid request"})

func refID(s string) string {
	if len(s) > 20 {
		return s[:20]
	}
	return s
}

func roundNo(matchNo string, fightNo int, ticketID int64) string {
	if matchNo != "" {
		return fmt.Sprintf("%s|%d", matchNo, fightNo)
	}
	return strconv.FormatInt(ticketID, 10)
}

// isInsufficient and isNotFound read the wallet's refusal the way the legacy gateway did, from its text.
func isInsufficient(err error) bool {
	m := strings.ToLower(err.Error())
	return walletflow.IsInsufficientBalance(err) || strings.Contains(m, "insufficient") || strings.Contains(m, "余额不足")
}

func isNotFound(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "not found") || strings.Contains(m, "不存在") || strings.Contains(m, "member")
}

type call struct {
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	cfg vdm.Config
}

// begin loads the config and checks the credentials; ok is false when the call is refused.
func begin(ctx context.Context, sc *svc.ServiceContext, apiKey, agentCode string) (*call, bool) {
	cfg, err := vendorcfg.Load[vdm.Config](ctx, sc.VendorCfg, vdm.Code)
	if err != nil || !cfg.CredsOK(apiKey, agentCode) {
		return nil, false
	}
	return &call{sc: sc, f: sc.Flow, cfg: cfg}, true
}

func (c *call) gameKey(ctx context.Context, account, transferNo string) string {
	if transferNo != "" {
		if o, _ := c.f.Orders().ByTransID(ctx, account, transferNo); o != nil && o.GameKey != "" {
			return o.GameKey
		}
	}
	return c.sc.Digmaan.PlayerGame(ctx, account)
}

// ---- get_balance ----------------------------------------------------------------------------------

func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.DigmaanBalanceReq) any {
	if req.ApiKey == "" || req.AgentCode == "" || req.LoginId == "" {
		return writeXML(balanceXML{StatusCode: statusGeneral, StatusText: "invalid request"})
	}
	c, ok := begin(ctx, sc, req.ApiKey, req.AgentCode)
	if !ok {
		return writeXML(balanceXML{StatusCode: statusAuthFailed, StatusText: "error : api key not found"})
	}
	b, err := c.f.BalanceOf(ctx, vdm.Code, req.LoginId, c.cfg.Currency())
	if err != nil || b.Code != int32(wallet.Code_SUCCESS) {
		logx.WithContext(ctx).Errorf("[cb|digmaan|u=%s] balance failed: %v", req.LoginId, err)
		return writeXML(balanceXML{StatusCode: statusSuspended, StatusText: "error : login id not found"})
	}
	return writeXML(balanceXML{StatusCode: statusOK, StatusText: "OK", Balance: &b.Yuan})
}

// ---- bet and cancel_bet ----------------------------------------------------------------------------

var (
	errSuspended = errors.New("digmaan: balance not readable")
	errFunds     = errors.New("digmaan: insufficient fund")
	errNoGame    = errors.New("digmaan: no game launched")
)

// refused is an answer given before any money moves: bad fields, bad credentials.
type refused struct{ r any }

func (*refused) Error() string { return "digmaan: refused" }

type betJob struct {
	c   *call
	req *types.DigmaanBetReq
}

type cancelJob struct {
	c   *call
	req *types.DigmaanCancelBetReq
}

// BetWallet and CancelWallet are Digmaan's side of a money callback (handler/callback.Vendor): the field and credential
// checks, and the replies.
type (
	BetWallet    struct{}
	CancelWallet struct{}
)

func (BetWallet) Open(ctx context.Context, sc *svc.ServiceContext, req *types.DigmaanBetReq) (*betJob, error) {
	if req.ApiKey == "" || req.AgentCode == "" || req.LoginId == "" || req.TicketId == 0 || req.StakeMoney == 0 {
		return nil, &refused{writeXML(betXML{StatusCode: statusGeneral, StatusText: "invalid request"})}
	}
	c, ok := begin(ctx, sc, req.ApiKey, req.AgentCode)
	if !ok {
		return nil, &refused{writeXML(betXML{StatusCode: statusAuthFailed, StatusText: "error : api key not found"})}
	}
	return &betJob{c: c, req: req}, nil
}

func (CancelWallet) Open(ctx context.Context, sc *svc.ServiceContext, req *types.DigmaanCancelBetReq) (*cancelJob, error) {
	if req.ApiKey == "" || req.AgentCode == "" || req.LoginId == "" || req.TicketId == 0 {
		return nil, &refused{writeXML(cancelXML{StatusCode: statusGeneral, StatusText: "invalid request"})}
	}
	c, ok := begin(ctx, sc, req.ApiKey, req.AgentCode)
	if !ok {
		return nil, &refused{writeXML(cancelXML{StatusCode: statusAuthFailed, StatusText: "error : api key not found"})}
	}
	return &cancelJob{c: c, req: req}, nil
}

func (BetWallet) Reply(_ context.Context, _ *betJob, res callback.Result, err error) any {
	before := res.Before.Yuan
	var ref *refused
	switch {
	case errors.As(err, &ref):
		return ref.r
	case errors.Is(err, callback.ErrLock):
		return writeXML(betXML{StatusCode: statusGeneral, StatusText: "lock timeout"})
	case errors.Is(err, callback.ErrNoPlayer), errors.Is(err, errSuspended):
		return writeXML(betXML{StatusCode: statusSuspended, StatusText: "error : player suspended"})
	case errors.Is(err, errFunds):
		return writeXML(betXML{StatusCode: statusInsufficient, StatusText: "error : insufficient fund", Balance: &before})
	case errors.Is(err, errNoGame):
		return writeXML(betXML{StatusCode: statusGeneral, StatusText: "error : game not found", Balance: &before})
	case err != nil && isInsufficient(err):
		return writeXML(betXML{StatusCode: statusInsufficient, StatusText: "error : insufficient fund", Balance: &before})
	case err != nil && isNotFound(err):
		return writeXML(betXML{StatusCode: statusSuspended, StatusText: "error : player suspended"})
	case err != nil:
		return writeXML(betXML{StatusCode: statusGeneral, StatusText: "error : bet failed", Balance: &before})
	case res.Duplicate: // a resend gets the answer its first call left
		bal := money.ToYuan(res.Row.BalanceNew)
		return writeXML(betXML{StatusCode: statusOK, StatusText: "OK", RefID: refID(res.Row.IntTransId), Balance: &bal})
	}
	return writeXML(betXML{StatusCode: statusOK, StatusText: "OK", RefID: res.Row.IntTransId, Balance: &res.After.Yuan})
}

func (CancelWallet) Reply(_ context.Context, _ *cancelJob, _ callback.Result, err error) any {
	var ref *refused
	switch {
	case errors.As(err, &ref):
		return ref.r
	case errors.Is(err, callback.ErrLock):
		return writeXML(cancelXML{StatusCode: statusGeneral, StatusText: "lock timeout"})
	case errors.Is(err, errNoGame):
		return writeXML(cancelXML{StatusCode: statusGeneral, StatusText: "error : game not found"})
	case err != nil:
		return writeXML(cancelXML{StatusCode: statusGeneral, StatusText: "error : cancel failed"})
	}
	return writeXML(cancelXML{StatusCode: statusOK, StatusText: "OK"})
}

// Bet takes a stake. Failures are kept under the ticket id; the order row carries the match and fight as its round.
func Bet(ctx context.Context, sc *svc.ServiceContext, j *betJob) (callback.Result, error) {
	c, req := j.c, j.req
	account, ticket := req.LoginId, strconv.FormatInt(req.TicketId, 10)
	round := roundNo(req.MatchNo, req.FightNo, req.TicketId)
	e := callback.Event{
		Vendor: vdm.Code, Account: account, Key: ticket, OrderKey: ticket, RoundID: ticket, RoundNo: round, Currency: c.cfg.Currency(),
		Amount: money.ToMinor(req.StakeMoney), Request: req, ReadBalance: true, FailRow: true,
	}
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, before walletflow.Balance) (callback.Fill, error) {
		if before.Code != int32(wallet.Code_SUCCESS) {
			logx.WithContext(ctx).Errorf("[cb|digmaan|u=%s] bet balance failed: code %d", account, before.Code)
			return callback.Fill{}, errSuspended
		}
		if before.Yuan < req.StakeMoney {
			return callback.Fill{}, errFunds
		}
		gk := c.gameKey(ctx, account, "")
		if gk == "" {
			logx.WithContext(ctx).Errorf("[cb|digmaan|u=%s] bet: no game key for the player (launch first)", account)
			return callback.Fill{}, errNoGame
		}
		return callback.Fill{GameKey: gk}, nil
	}
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.RoundID, row.GameID, row.IntTransId = round, req.ArenaCode, refID(row.IntTransId)
	}
	// queued for the settlement sweeper, which reads Digmaan's processed tickets
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if sc.DigmaanQueue != nil {
			if err := sc.DigmaanQueue.Enqueue(ctx, account, ticket); err != nil {
				logx.WithContext(ctx).Infof("[cb|digmaan|u=%s|k=%s] enqueue pending bet failed ticket=%s: %v", account, ticket, ticket, err)
			}
		}
	}
	return sc.Callback.Bet(ctx, e)
}

// CancelBet refunds a ticket's stake, recorded as "cancel:<ticket_id>". The stake and game come from the bet, read inside the
// lock; a ticket never seen refunds 0.
func CancelBet(ctx context.Context, sc *svc.ServiceContext, j *cancelJob) (callback.Result, error) {
	c, req := j.c, j.req
	account, ticket := req.LoginId, strconv.FormatInt(req.TicketId, 10)
	cancelKey := "cancel:" + ticket
	e := callback.Event{Vendor: vdm.Code, Account: account, Key: cancelKey, OrderKey: ticket, RoundID: cancelKey, Currency: c.cfg.Currency(), Request: req, FailRow: true}
	return sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		orig, _ := c.f.Orders().ByTransID(ctx, account, ticket)
		refund, round := 0.0, ticket
		if orig != nil {
			refund = money.ToYuan(orig.Amount)
			if orig.RoundID != "" {
				round = orig.RoundID
			}
		}
		gk := c.gameKey(ctx, account, ticket)
		if gk == "" {
			logx.WithContext(ctx).Errorf("[cb|digmaan|u=%s|k=%s] cancel: no game key for the player", account, ticket)
			return callback.Result{}, errNoGame
		}
		e.GameKey, e.Amount = gk, money.ToMinor(refund)
		e.Audit = func(row *orders.Info, _ callback.Result) {
			row.RoundID, row.WalletLogId, row.Balance, row.IntTransId = round, "", 0, refID(row.IntTransId)
		}
		// the ticket is closed: out of the settlement sweeper's queue
		e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
			if sc.DigmaanQueue != nil {
				_ = sc.DigmaanQueue.Dequeue(ctx, account, ticket)
			}
		}
		return tx.Cancel(ctx, e)
	})
}

// ---- launch page ----------------------------------------------------------------------------------

func text(code int, s string) any {
	return vendorhttp.Raw{Code: code, ContentType: "text/plain; charset=utf-8", Body: []byte(s)}
}

// LaunchPage is the one-time page a launch url points to: it posts the Digmaan session to the game.
func LaunchPage(ctx context.Context, sc *svc.ServiceContext, req *types.DigmaanLaunchReq) any {
	if req.T == "" {
		return text(http.StatusBadRequest, "missing token")
	}
	p, err := sc.Digmaan.TakeLaunch(ctx, req.T)
	if err != nil || p == nil {
		return text(http.StatusBadRequest, "invalid or expired token")
	}
	page := fmt.Sprintf(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>DIGMAAN</title></head><body>
<form name="myform" action="%s" method="post">
<input type="hidden" name="session_id" value="%s" />
<input type="hidden" name="lang" value="%s" />
<input type="hidden" name="login_id" value="%s" />
</form>
<script type="text/javascript">document.myform.submit();</script>
</body></html>`, html.EscapeString(p.ActionURL), html.EscapeString(p.SessionID), html.EscapeString(p.Lang), html.EscapeString(p.LoginID))
	return vendorhttp.Raw{Code: http.StatusOK, ContentType: "text/html; charset=utf-8", Body: []byte(page)}
}
