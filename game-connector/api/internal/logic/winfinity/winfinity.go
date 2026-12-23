// Package winfinity holds the logic behind Winfinity's wallet callback. Winfinity posts an RS256 JWT as the raw request body;
// its claims (or their "payload") are the call, and "com" is the command: 0 balance, 1 pay in (a bet), 2 pay out (a win),
// 3 refund, 6 expire master session, 8 finish round, 9 promo pay out.
//
// Every answer is HTTP 200 {data:{transaction, balance, timestamp}} or {error:{code, message}}, except a body that is not a
// valid token, which is HTTP 400. A pay in opens an order under its tid and remembers it as an open bet of the table (master
// session + table); the pay out settles the bet named by refid; finish round settles the table's bets still open at 0.
package winfinity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vwf "oa.98ent.com/p9/game-connector/pkg/vendors/winfinity"

	"github.com/zeromicro/go-zero/core/logx"
)

// The commands.
const (
	comGetBalance   = 0
	comPayIn        = 1
	comPayOut       = 2
	comRefund       = 3
	comExpireMaster = 6
	comFinishRound  = 8
	comPromoPayOut  = 9
)

// partnerReq is the decoded token.
type partnerReq struct {
	Com       int     `json:"com"`
	TID       string  `json:"tid"`
	MSID      string  `json:"msid"`
	TBID      string  `json:"tbid"`
	UID       string  `json:"uid"`
	Currency  string  `json:"cur"`
	GameType  string  `json:"gtp"`
	SID       string  `json:"sid"`
	GID       string  `json:"gid"`
	Sum       float64 `json:"sum"`
	Timestamp int64   `json:"timestamp"`
	RefID     string  `json:"refid"`
	PromoID   string  `json:"promoId"`
	PromoType string  `json:"promoType"`
	PartnerID string  `json:"partnerId"`
}

type respData struct {
	Transaction string  `json:"transaction,omitempty"`
	Balance     float64 `json:"balance"`
	Timestamp   int64   `json:"timestamp"`
}

type respError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	Data  *respData  `json:"data,omitempty"`
	Error *respError `json:"error,omitempty"`
}

func errResp(code int, msg string) response {
	return response{Error: &respError{Code: code, Message: msg}}
}

func okResp(balance float64, sid string) response {
	return response{Data: &respData{Transaction: sid, Balance: balance, Timestamp: time.Now().UnixMicro()}}
}

func badRequest(msg string) vendorhttp.Status {
	return vendorhttp.Status{Code: http.StatusBadRequest, Body: errResp(400, msg)}
}

// Dispatch verifies the token that is the request body and serves the command inside it. The result is the body to send, or
// a vendorhttp.Status for the HTTP 400 of a body that is not a valid token.
func Dispatch(ctx context.Context, sc *svc.ServiceContext, token string) any {
	l := logx.WithContext(ctx)
	claims, err := sc.WinfinityKeys.Claims(ctx, token)
	if err != nil {
		l.Errorf("[winfinity] invalid token: %v", err)
		return badRequest("Invalid JWT token")
	}
	var req partnerReq
	if err := json.Unmarshal(claims, &req); err != nil {
		l.Errorf("[winfinity] bad claims: %v", err)
		return badRequest("Bad request")
	}
	c := &call{ctx: ctx, sc: sc, f: sc.Flow, st: sc.Winfinity, req: &req}
	switch req.Com {
	case comGetBalance:
		return c.getBalance()
	case comPayIn:
		return c.payIn()
	case comPayOut:
		return c.payOut()
	case comRefund:
		return c.refund()
	case comExpireMaster:
		return c.expireMaster()
	case comFinishRound:
		return c.finishRound()
	case comPromoPayOut:
		return c.promoPayOut()
	default:
		return errResp(400, "Unsupported command")
	}
}

// call is one command being served.
type call struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	st  *vwf.State
	req *partnerReq
}

func (c *call) tag(account string) string {
	return "[cb|winfinity|u=" + account + "|k=" + c.req.TID + "]"
}

// locked runs fn under the player's wallet lock; a lock that cannot be had is an unknown error.
func (c *call) locked(account string, fn func(ctx context.Context) response) response {
	var out response
	err := c.f.WithUser(c.ctx, walletflow.ParseUsername(account), func(ctx context.Context) error {
		out = fn(ctx)
		return nil
	})
	if err != nil {
		logx.WithContext(c.ctx).Errorf("%s lock failed: %v", c.tag(account), err)
		return errResp(500, "Unknown error")
	}
	return out
}

// failed records a failed wallet call in the audit table only.
func (c *call) failed(account, transID, reason string) {
	c.f.Orders().Failed(c.ctx, &orders.Info{UserID: account, RoundID: c.req.GID, TransId: transID, IntTransId: c.sc.ID.String(), CreateTime: time.Now()}, c.req, reason)
}

func (c *call) getBalance() response {
	sess, ok := c.st.Session(c.ctx, c.req.MSID)
	if !ok || sess.PlayerID == "" {
		return errResp(601, "Wrong session identifier")
	}
	account := c.st.LoginName(c.ctx, sess.PlayerID)
	bal, err := c.f.BalanceOf(c.ctx, vwf.Code, account, "")
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[winfinity] balance failed: %v", err)
		return errResp(500, "Unknown error")
	}
	return response{Data: &respData{Balance: bal.Yuan, Timestamp: time.Now().UnixMicro()}}
}

// The money commands run on the shared flow (ledger/callback); what is left here is Winfinity's own checks, the rows it
// keeps and its answers.
var (
	errBadRequest = errors.New("winfinity: bad request")
	errNoPayIn    = errors.New("winfinity: pay in not found")
	errPending    = errors.New("winfinity: pending list update failed") // the money moved, the book-keeping after it did not
)

// event is what every money command has in common.
func (c *call) event(account, key, orderKey string) callback.Event {
	req := c.req
	return callback.Event{Vendor: vwf.Code, Account: account, Key: key, OrderKey: orderKey, RoundID: req.GID, RoundNo: req.GID, GameKey: req.TBID, Request: req}
}

// answer maps a failed command to its reply. Anything else is the wallet refusing the call.
func answer(err error, insufficient, wallet response) response {
	switch {
	case errors.Is(err, callback.ErrLock), errors.Is(err, errPending):
		return errResp(500, "Unknown error")
	case errors.Is(err, errNoPayIn):
		return errResp(650, "Could not make PayOut request because PayIn transaction is not found")
	case errors.Is(err, errBadRequest), errors.Is(err, callback.ErrNoPlayer):
		return errResp(400, "Bad request")
	case errors.Is(err, callback.ErrInsufficient), strings.Contains(err.Error(), "insufficient balance"):
		return insufficient
	}
	return wallet
}

// responseOf is the reply stored with the audit row and returned: the balance and the row's own transaction id.
func responseOf(res callback.Result) any { return okResp(res.After.Yuan, res.Row.IntTransId) }

func (c *call) payIn() response {
	req := c.req
	account := c.st.LoginName(c.ctx, req.UID)
	var pending error
	e := c.event(account, req.TID, req.TID)
	e.Amount, e.BalanceFirst, e.FailRow = money.ToMinor(req.Sum), true, true
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.GameID, row.GameKey, row.Currency, row.Balance = req.TBID, "", res.After.Currency, res.After.Minor
	}
	e.Response = responseOf
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		pending = c.st.AddPending(ctx, req.MSID, req.TBID, req.TID)
	}
	res, err := c.sc.Callback.Bet(c.ctx, e)
	if err == nil && pending != nil {
		err = errPending
	}
	if err != nil {
		return answer(err, errResp(600, "Not enough funds for current operation"), errResp(500, "Unknown error"))
	}
	if res.Duplicate {
		return okResp(res.Before.Yuan, res.Row.IntTransId)
	}
	return res.Body.(response)
}

func (c *call) payOut() response {
	req := c.req
	account := c.st.LoginName(c.ctx, req.UID)
	creditKey := "credit_" + req.TID
	var orig *orders.Info
	var pending error
	e := c.event(account, creditKey, req.RefID)
	e.Amount, e.BalanceFirst = money.ToMinor(req.Sum), true
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		if req.RefID == "" {
			return callback.Fill{}, errNoPayIn
		}
		o, err := c.f.Orders().ByTransID(ctx, account, req.RefID)
		if o == nil || err != nil {
			return callback.Fill{}, errBadRequest
		}
		orig = o
		return callback.Fill{}, nil
	}
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.OrderID, row.GameID, row.GameKey, row.Currency, row.Balance = req.TID, req.TBID, "", "", 0 // kept under this transaction; the wallet order is the bet's
	}
	e.Response = responseOf
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		l := logx.WithContext(ctx)
		if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vwf.Code, Username: account, GameKey: req.TBID, OrderKey: req.RefID, Valid: money.ToYuan(orig.Amount)}); err != nil {
			l.Infof("%s pay out confirm valid failed (ignored): %v", c.tag(account), err)
		}
		if pending = c.st.RemovePending(ctx, req.MSID, req.TBID, req.RefID); pending != nil {
			l.Errorf("%s remove pending bet failed: %v", c.tag(account), pending)
		}
	}
	res, err := c.sc.Callback.Settle(c.ctx, e)
	if err == nil && pending != nil {
		err = errPending
	}
	if err != nil {
		if !errors.Is(err, errBadRequest) && !errors.Is(err, errNoPayIn) && !errors.Is(err, errPending) && !errors.Is(err, callback.ErrLock) &&
			!errors.Is(err, callback.ErrNoPlayer) && !errors.Is(err, wallet.ErrInvalidOrderStatus) {
			c.failed(account, creditKey, "SettleOrder failed: "+callback.Reason(err))
		}
		return answer(err, errResp(500, "Unknown error"), errResp(500, "Unknown error"))
	}
	if res.Duplicate {
		return okResp(res.Before.Yuan, res.Row.IntTransId)
	}
	return res.Body.(response)
}

func (c *call) refund() response {
	req := c.req
	account := c.st.LoginName(c.ctx, req.UID)
	rollbackKey := "rollback_" + req.TID
	orig, _ := c.f.Orders().ByTransID(c.ctx, account, req.RefID)
	var pending error
	e := c.event(account, rollbackKey, req.RefID)
	if orig != nil {
		e.Amount = orig.Amount
	}
	e.BalanceFirst, e.FailRow, e.FailKey = true, true, req.TID
	e.BeforeMoney = func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
		if orig == nil {
			return callback.Fill{}, errBadRequest
		}
		return callback.Fill{}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) { // the row is kept under the bet's own id
		row.TransId, row.GameID, row.GameKey, row.TransType, row.Currency, row.Balance = req.RefID, req.TBID, "", "rollback", res.Before.Currency, 0
	}
	e.Response = responseOf
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if pending = c.st.RemovePending(ctx, req.MSID, req.TBID, req.RefID); pending != nil {
			logx.WithContext(ctx).Errorf("%s remove pending bet failed: %v", c.tag(account), pending)
		}
	}
	res, err := c.sc.Callback.Cancel(c.ctx, e)
	if err == nil && pending != nil {
		err = errPending
	}
	if err != nil {
		return answer(err, errResp(400, "Bad request"), errResp(400, "Bad request"))
	}
	if res.Duplicate {
		return okResp(res.Before.Yuan, res.Row.IntTransId)
	}
	return res.Body.(response)
}

// expireMaster ends the master session, answering the balance.
func (c *call) expireMaster() response {
	bal := c.getBalance()
	if bal.Error != nil {
		return bal
	}
	if err := c.st.EndSession(c.ctx, c.req.MSID); err != nil {
		return errResp(400, "Bad request")
	}
	return okResp(bal.Data.Balance, "")
}

// finishRound settles every bet of the table still open, at 0: the round is over and no payout came.
func (c *call) finishRound() response {
	req := c.req
	bal := c.getBalance()
	if bal.Error != nil {
		return bal
	}
	sess, ok := c.st.Session(c.ctx, req.MSID)
	if !ok || sess.PlayerID == "" {
		return errResp(601, "Wrong session identifier")
	}
	if sess.PlayerID != req.UID {
		return errResp(400, "Bad request")
	}
	betNos, err := c.st.Pending(c.ctx, req.MSID, req.TBID)
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[winfinity] read pending bets failed: %v", err)
		return errResp(500, "Unknown error")
	}
	account := c.st.LoginName(c.ctx, req.UID)
	out := c.locked(account, func(ctx context.Context) response {
		l := logx.WithContext(ctx)
		for _, betNo := range betNos {
			existing, err := c.f.Orders().ByTransID(ctx, account, betNo)
			if err != nil {
				l.Errorf("%s read order failed betNo=%s: %v", c.tag(account), betNo, err)
				return errResp(500, "Unknown error")
			}
			if existing == nil {
				l.Infof("%s order not found betNo=%s, skipping", c.tag(account), betNo)
				continue
			}
			betAmount := money.ToYuan(existing.Amount)
			if _, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vwf.Code, Username: account, GameKey: req.TBID, OrderKey: betNo, Payout: 0}); err != nil {
				l.Errorf("%s finish round settle failed betNo=%s: %v", c.tag(account), betNo, err)
				return errResp(500, "Unknown error")
			}
			if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vwf.Code, Username: account, GameKey: req.TBID, OrderKey: betNo, Valid: betAmount}); err != nil {
				l.Infof("%s finish round confirm valid failed betNo=%s (ignored): %v", c.tag(account), betNo, err)
			}
			if err := c.st.RemovePending(ctx, req.MSID, req.TBID, betNo); err != nil {
				l.Errorf("%s remove pending bet failed: %v", c.tag(account), err)
				return errResp(500, "Unknown error")
			}
		}
		return response{}
	})
	if out.Error != nil {
		return out
	}
	return okResp(bal.Data.Balance, "")
}

func (c *call) promoPayOut() response {
	req := c.req
	bal := c.getBalance()
	if bal.Error != nil {
		return bal
	}
	account := c.st.LoginName(c.ctx, req.UID)
	promoKey := "promo_" + req.TID
	e := c.event(account, promoKey, req.TID)
	e.Amount = money.ToMinor(req.Sum)
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.GameID, row.GameKey, row.TransType, row.Currency, row.Balance = req.TBID, "", "settle", "", 0
	}
	e.Response = responseOf
	res, err := c.sc.Callback.Direct(c.ctx, e)
	if err != nil {
		if !errors.Is(err, callback.ErrLock) && !errors.Is(err, callback.ErrNoPlayer) {
			c.failed(account, req.TID, "SettleOrder failed: "+callback.Reason(err))
		}
		return answer(err, errResp(500, "Unknown error"), errResp(500, "Unknown error"))
	}
	if res.Duplicate {
		return okResp(bal.Data.Balance, res.Row.IntTransId)
	}
	return res.Body.(response)
}
