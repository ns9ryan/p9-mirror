// Package v8poker holds the logic behind V8 Poker's wallet callback. V8 calls one GET URL; the query carries agent, timestamp,
// param (AES-ECB encrypted query string) and key (MD5 of agent + timestamp + md5 key), and the sub-command is "s" inside the
// decrypted param: 1001 balance, 1002 bet, 1003 settle, 1004 order status, 1005 cancel.
//
// Every answer is HTTP 200 {"m":"/channelHandle","s":<sub-command>,"d":{code, ...}}; code 0 is success. A bet opens an order
// under its orderId, or, when the round already has one open, is appended onto it (V8 sends one settle per round even for
// several bets). The settle is recorded as "return_<orderId>", a cancel as "cancel_<orderId>"; a repeat is answered with the
// balance its first answer left.
package v8poker

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vv8 "oa.98ent.com/p9/game-connector/pkg/vendors/v8poker"

	"github.com/zeromicro/go-zero/core/logx"
)

// V8's result codes.
const (
	codeSuccess        = 0
	codeInsufficient   = 1
	codeAccountMissing = 2
	codeParamError     = 5
	codeDecryptError   = 6
	codeMD5Error       = 7
	codeUnknownSubType = 8
	codeAgentNotFound  = 10
	codeInternalError  = 13

	statusSuccess    = 1
	statusProcessing = 3
	statusNoOrder    = 4
)

// resp is the outer JSON shell.
type resp struct {
	M string `json:"m"`
	S int    `json:"s"`
	D any    `json:"d"`
}

type balanceData struct {
	Code    int    `json:"code"`
	Account string `json:"account,omitempty"`
	// money is always present, even 0.00 (a bet that exhausts the balance): V8's client treats a 1002 / 1003 answer without it
	// as an error although the order succeeded
	Money float64 `json:"money"`
}

type statusData struct {
	Code   int `json:"code"`
	Status int `json:"status,omitempty"`
}

func okBalance(s int, account string, m float64) resp {
	return resp{M: "/channelHandle", S: s, D: balanceData{Code: codeSuccess, Account: account, Money: m}}
}

func okStatus(s, status int) resp {
	return resp{M: "/channelHandle", S: s, D: statusData{Code: codeSuccess, Status: status}}
}

func errResp(s, code int) resp { return resp{M: "/channelHandle", S: s, D: balanceData{Code: code}} }

// BadBody is what a query that cannot be read gets.
var BadBody any = errResp(0, codeParamError)

// round2 floors a balance to 2 places; it never rounds up.
func round2(v float64) float64 { return money.FloorBal(v, 2) }

func paramGet(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != "" {
			return v
		}
	}
	return ""
}

func parseFloat(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

// normalizeAccount strips an optional "agent_" prefix, so a callback maps onto our account name.
func normalizeAccount(account, agent string) string {
	account = strings.TrimSpace(account)
	if agent != "" {
		account = strings.TrimPrefix(account, agent+"_")
	}
	return account
}

// replayBalance is the balance of a record already processed.
func replayBalance(o *orders.Info) float64 { return round2(money.ToYuan(o.BalanceNew)) }

// Seamless verifies and decrypts the call, then serves its sub-command.
func Seamless(ctx context.Context, sc *svc.ServiceContext, req *types.V8pokerReq) any {
	cfg, err := vendorcfg.Load[vv8.Config](ctx, sc.VendorCfg, vv8.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|v8poker] config unavailable, request refused: %v", err)
		return errResp(0, codeMD5Error)
	}
	if req.Agent == "" || req.Timestamp == "" || req.Param == "" || req.Key == "" {
		return errResp(0, codeParamError)
	}
	if cfg.Agent != "" && req.Agent != cfg.Agent {
		return errResp(0, codeAgentNotFound)
	}
	if !vv8.VerifyKey(req.Agent, req.Timestamp, cfg.MD5Key, req.Key) {
		return errResp(0, codeMD5Error)
	}
	plain, err := vv8.DecryptParam(req.Param, cfg.DESKey)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|v8poker] decrypt param failed: %v", err)
		return errResp(0, codeDecryptError)
	}
	params, err := vv8.ParseParamMap(plain)
	if err != nil {
		return errResp(0, codeParamError)
	}
	c := &call{ctx: ctx, sc: sc, f: sc.Flow, params: params, agent: req.Agent}
	s := int(parseFloat(paramGet(params, "s")))
	switch s {
	case 1001:
		return c.balance()
	case 1002:
		return c.bet()
	case 1003:
		return c.settle()
	case 1004:
		return c.orderStatus()
	case 1005:
		return c.cancel()
	default:
		return errResp(s, codeUnknownSubType)
	}
}

// call is one verified request.
type call struct {
	ctx    context.Context
	sc     *svc.ServiceContext
	f      *walletflow.Flow
	params map[string]string
	agent  string
}

func (c *call) account() string { return normalizeAccount(paramGet(c.params, "account"), c.agent) }

func (c *call) balance() resp {
	account := c.account()
	if account == "" {
		return errResp(1001, codeParamError)
	}
	bal, err := c.f.BalanceOf(c.ctx, vv8.Code, account, paramGet(c.params, "currency"))
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[cb|v8poker|u=%s] balance failed: %v", account, err)
		return errResp(1001, codeAccountMissing)
	}
	return okBalance(1001, account, round2(bal.Yuan))
}

// The money commands run on the shared flow (ledger/callback); what is left here is V8's own checks, the rows it keeps and its
// answers.

// money answers a finished command: every failure is code 13 unless the flow says otherwise.
func (c *call) answer(s int, res callback.Result, err error, ok func(callback.Result) resp) resp {
	switch {
	case err == nil:
		return ok(res)
	case errors.Is(err, callback.ErrNoPlayer):
		return errResp(s, codeAccountMissing)
	}
	return errResp(s, codeInternalError)
}

func (c *call) event(account, key, orderKey, round, game, ccy string, amount int64) callback.Event {
	return callback.Event{Vendor: vv8.Code, Account: account, Key: key, OrderKey: orderKey, RoundID: round, RoundNo: round, GameKey: game, Currency: ccy,
		Amount: amount, Request: c.params, FailRow: true}
}

func (c *call) bet() resp {
	p := c.params
	account := c.account()
	orderID := paramGet(p, "orderId", "orderid")
	gameNo := paramGet(p, "gameNo", "gameno", "gameId")
	kindID := paramGet(p, "kindId", "KindID", "kindID")
	ccy := paramGet(p, "currency")
	stake := parseFloat(paramGet(p, "money"))
	if account == "" || orderID == "" || kindID == "" || stake <= 0 {
		return errResp(1002, codeParamError)
	}
	// a repeat is answered, and an under-funded bet refused, before the lock is taken
	if existing, _ := c.f.Orders().ByTransID(c.ctx, account, orderID); existing != nil {
		return okBalance(1002, account, replayBalance(existing))
	}
	bal, err := c.f.BalanceOf(c.ctx, vv8.Code, account, ccy)
	if err != nil {
		return errResp(1002, codeAccountMissing)
	}
	if bal.Yuan < stake {
		return errResp(1002, codeInsufficient)
	}
	e := c.event(account, orderID, orderID, gameNo, kindID, ccy, money.ToMinor(stake))
	e.Category = 1
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.GameID, row.GameKey, row.Balance = kindID, "", bal.Minor
	}
	e.Response = func(res callback.Result) any { return okBalance(1002, account, round2(res.After.Yuan)) }
	res, err := c.sc.Callback.Wager(c.ctx, e)
	switch {
	case err == nil && res.Duplicate:
		return okBalance(1002, account, replayBalance(res.Row))
	case err == nil:
		return res.Body.(resp)
	case errors.Is(err, callback.ErrNoPlayer):
		return errResp(1002, codeAccountMissing)
	case res.Bet != nil: // a stake added to the round's open order: any failure is an internal one
		return errResp(1002, codeInternalError)
	}
	low := strings.ToLower(err.Error())
	if errors.Is(err, callback.ErrInsufficient) || strings.Contains(low, "insufficient") || strings.Contains(low, "余额不足") {
		return errResp(1002, codeInsufficient)
	}
	return errResp(1002, codeInternalError)
}

// resolveBetOrder finds the 1002 bet a 1003 settle is for. V8 often sends orderId=WIN_<gameNo> on the payout while the bet used
// another id.
func (c *call) resolveBetOrder(account, orderID, gameNo string) *orders.Info {
	st := c.f.Orders()
	if orderID != "" {
		if bet, _ := st.ByTransID(c.ctx, account, orderID); bet != nil && bet.TransType == "bet" {
			return bet
		}
		for _, prefix := range []string{"WIN_", "LOSE_", "RETURN_", "win_", "lose_", "return_"} {
			if strings.HasPrefix(orderID, prefix) {
				if bet, _ := st.ByTransID(c.ctx, account, strings.TrimPrefix(orderID, prefix)); bet != nil {
					return bet
				}
			}
		}
	}
	if gameNo != "" {
		if open, _ := st.OpenBets(c.ctx, account, gameNo); len(open) > 0 {
			return open[0]
		}
		if bet, _ := st.FirstByRoundID(c.ctx, account, gameNo); bet != nil {
			return bet
		}
	}
	return nil
}

func (c *call) settle() resp {
	p := c.params
	account := c.account()
	orderID := paramGet(p, "orderId", "orderid")
	gameNo := paramGet(p, "gameNo", "gameno", "gameId")
	kindID := paramGet(p, "kindId", "KindID", "kindID")
	ccy := paramGet(p, "currency")
	payout := parseFloat(paramGet(p, "money"))
	totalBet := parseFloat(paramGet(p, "totalBet", "AllBet", "allBet"))
	validBet := parseFloat(paramGet(p, "validBet", "CellScore", "cellScore"))
	if account == "" || orderID == "" {
		return errResp(1003, codeParamError)
	}
	settleKey := "return_" + orderID
	if existing, _ := c.f.Orders().ByTransID(c.ctx, account, settleKey); existing != nil {
		return okBalance(1003, account, replayBalance(existing))
	}
	betOrder := c.resolveBetOrder(account, orderID, gameNo)
	transferNo := orderID
	if betOrder != nil {
		if betOrder.TransId != "" {
			transferNo = betOrder.TransId
		} else if betOrder.OrderID != "" {
			transferNo = betOrder.OrderID
		}
		if kindID == "" {
			kindID = betOrder.GameID
		}
		if gameNo == "" {
			gameNo = betOrder.RoundID
		}
		if totalBet == 0 {
			all, _ := c.f.Orders().List(c.ctx, account)
			for _, leg := range orders.Chain(all, gameNo, betOrder) {
				totalBet += math.Abs(money.ToYuan(leg.Amount))
			}
		}
		if ccy == "" {
			ccy = betOrder.Currency
		}
	}
	if kindID == "" {
		logx.WithContext(c.ctx).Errorf("[cb|v8poker|u=%s|k=%s] settle missing kindId orderId=%s gameNo=%s", account, orderID, orderID, gameNo)
		return errResp(1003, codeParamError)
	}
	e := c.event(account, settleKey, transferNo, gameNo, kindID, ccy, money.ToMinor(payout))
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.OrderID, row.GameID, row.GameKey, row.Balance = orderID, kindID, "", 0
	}
	e.Response = func(res callback.Result) any { return okBalance(1003, account, round2(res.After.Yuan)) }
	if betOrder == nil && payout == 0 && totalBet == 0 {
		// nothing to settle and nothing paid: acknowledged with the balance as it is, no wallet call
		e.ReadBalance = true
		e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
			logx.WithContext(ctx).Infof("[cb|v8poker|u=%s|k=%s] settle with no prior bet, zero ack orderId=%s gameNo=%s kindId=%s", account, orderID, orderID, gameNo, kindID)
			return callback.Fill{Skip: true}, nil
		}
		e.Audit = func(row *orders.Info, _ callback.Result) {
			row.OrderID, row.GameID, row.GameKey, row.Balance, row.WalletLogId = orderID, kindID, "", 0, ""
		}
	} else {
		e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
			logx.WithContext(ctx).Infof("[cb|v8poker|u=%s|k=%s] settle orderId=%s transferNo=%s gameNo=%s kindId=%s money=%.2f totalBet=%.2f", account, orderID, orderID, transferNo, gameNo, kindID, payout, totalBet)
			return callback.Fill{}, nil
		}
		e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
			deferToSweeper := validBet <= 0
			if validBet > 0 {
				if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vv8.Code, Username: account, GameKey: kindID, OrderKey: transferNo, Valid: validBet, BetCap: totalBet}); err != nil {
					logx.WithContext(ctx).Errorf("[cb|v8poker|u=%s|k=%s] confirm valid failed, deferring to the sweeper: %v", account, transferNo, err)
					deferToSweeper = true
				}
			}
			if deferToSweeper {
				c.queueValidBet(ctx, account, transferNo, gameNo, kindID)
			}
		}
	}
	res, err := c.sc.Callback.Settle(c.ctx, e)
	return c.answer(1003, res, err, func(res callback.Result) resp {
		if res.Duplicate {
			return okBalance(1003, account, replayBalance(res.Row))
		}
		return res.Body.(resp)
	})
}

func (c *call) orderStatus() resp {
	account := c.account()
	orderID := paramGet(c.params, "orderId", "orderid")
	if account == "" || orderID == "" {
		return errResp(1004, codeParamError)
	}
	st := c.f.Orders()
	if settle, _ := st.ByTransID(c.ctx, account, "return_"+orderID); settle != nil {
		return okStatus(1004, statusSuccess)
	}
	if cancel, _ := st.ByTransID(c.ctx, account, "cancel_"+orderID); cancel != nil {
		return okStatus(1004, statusSuccess)
	}
	if bet, _ := st.ByTransID(c.ctx, account, orderID); bet != nil {
		if bet.Status == orders.StatusOpen {
			return okStatus(1004, statusProcessing)
		}
		return okStatus(1004, statusSuccess)
	}
	return okStatus(1004, statusNoOrder)
}

func (c *call) cancel() resp {
	p := c.params
	account := c.account()
	orderID := paramGet(p, "orderId", "orderid")
	refund := parseFloat(paramGet(p, "money"))
	ccy := paramGet(p, "currency")
	if account == "" || orderID == "" {
		return errResp(1005, codeParamError)
	}
	cancelKey := "cancel_" + orderID
	st := c.f.Orders()
	if existing, _ := st.ByTransID(c.ctx, account, cancelKey); existing != nil {
		return okStatus(1005, statusSuccess)
	}
	if settle, _ := st.ByTransID(c.ctx, account, "return_"+orderID); settle != nil {
		return okStatus(1005, statusSuccess)
	}
	now := time.Now()
	betOrder, _ := st.ByTransID(c.ctx, account, orderID)
	if betOrder == nil {
		// a cancel of an order that never existed is a success: a record of it, with the balance as it is, and no lock
		var minor int64
		if b, err := c.f.BalanceOf(c.ctx, vv8.Code, account, ccy); err == nil {
			minor = b.Minor
		}
		out := okStatus(1005, statusSuccess)
		st.Save(c.ctx, &orders.Info{
			TransId: cancelKey, OrderID: orderID, UserID: account, Amount: money.ToMinor(refund), Currency: ccy, TransType: "cancel", BalanceNew: minor,
			IntTransId: c.sc.ID.String(), Status: orders.StatusCancelled, CreateTime: now, UpdateTime: now,
		}, c.params, out, "")
		return out
	}
	if refund <= 0 {
		refund = money.ToYuan(betOrder.Amount)
	}
	if ccy == "" {
		ccy = betOrder.Currency
	}
	e := c.event(account, cancelKey, orderID, betOrder.RoundID, betOrder.GameID, ccy, money.ToMinor(refund))
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.GameID, row.GameKey, row.Balance = betOrder.GameID, "", 0
	}
	res, err := c.sc.Callback.Cancel(c.ctx, e)
	return c.answer(1005, res, err, func(res callback.Result) resp {
		if res.Duplicate { // a retry that came in while the first was running
			return okBalance(1005, account, replayBalance(res.Row))
		}
		return okStatus(1005, statusSuccess)
	})
}

// queueValidBet links the order to its gameNo (to match the S6 slip) and queues it for the valid-bet sweeper. Best effort: the settle
// itself went through.
func (c *call) queueValidBet(ctx context.Context, account, transferNo, gameNo, kindID string) {
	if c.sc.V8Poker == nil || c.sc.V8Queue == nil {
		return
	}
	_ = c.sc.V8Poker.StoreMeta(ctx, vv8.OrderMeta{PlayerID: account, OrderID: transferNo, RoundNo: gameNo, KindID: kindID})
	if err := c.sc.V8Queue.Enqueue(ctx, account, transferNo); err != nil {
		logx.WithContext(ctx).Infof("[cb|v8poker|u=%s|k=%s] enqueue vb_pending failed orderId=%s: %v", account, transferNo, transferNo, err)
	}
}
