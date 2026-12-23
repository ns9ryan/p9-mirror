// Package btgaming holds the logic behind BTgaming's wallet callbacks. Every answer is HTTP 200
// {"status":{code,message,datetime},"data":{balance,currency,tran_id}}; amounts are decimal strings.
//
// /transfer does four things by transfer_type: start (bet, amount <= 0), end (settle, amount = gross payout),
// refund (cancel a start whose end never came) and reward (a bonus with no earlier start). Retries are
// recognised by trans_details.order_id: a repeated start/end/refund answers 5106.
package btgaming

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vbt "oa.98ent.com/p9/game-connector/pkg/vendors/btgaming"

	"github.com/zeromicro/go-zero/core/logx"
)

// BTgaming's status codes.
const (
	codeOK           = 1000
	codeAuthInvalid  = 5001
	codeBadParams    = 5002
	codeInsufficient = 5101
	codeTxnNotExist  = 5105 // must not be used for start
	codeTxnSettled   = 5106
	codeSomethingBad = 5201
	// 5103 (player suspended) and 5104 (game closed) must never be used for end/refund: BTgaming would keep
	// retrying them. Failures of those answer 5201.
)

type status struct {
	Code     int    `json:"code"`
	Message  string `json:"message"`
	Datetime string `json:"datetime"`
}

type data struct {
	Balance  string `json:"balance"`
	Currency string `json:"currency"`
	TranID   string `json:"tran_id"`
}

type rsp struct {
	Status status `json:"status"`
	Data   *data  `json:"data,omitempty"`
}

func now() string { return time.Now().In(vbt.UTCMinus4).Format(time.RFC3339) }

func fmtMoney(yuan float64) string {
	return strconv.FormatFloat(money.FloorBal(yuan, 2), 'f', 2, 64)
}

func ok(tran, ccy string, bal float64) rsp {
	return rsp{Status: status{codeOK, "Success.", now()}, Data: &data{fmtMoney(bal), ccy, tran}}
}

func fail(code int, msg string) rsp { return rsp{Status: status{code, msg, now()}} }

// settled answers the repeat of something already processed; the balance is echoed like a normal ack.
func settled(tran, ccy string, bal float64) rsp {
	return rsp{Status: status{codeTxnSettled, "The transction was settled.", now()}, Data: &data{fmtMoney(bal), ccy, tran}}
}

// BadBody is what a body that is not JSON gets.
var BadBody = fail(codeBadParams, "Bad format parameters (body)")

var denied = fail(codeAuthInvalid, "Authorization invalid.")

type transDetails struct {
	RoundID string `json:"round_id"`
	OrderID string `json:"order_id"`
}

type betform struct {
	ValidBet string `json:"valid_bet"`
}

// authorize checks the caller's IP and the auth_code of the raw body.
func authorize(ctx context.Context, sc *svc.ServiceContext, req *types.BtgamingReq) (vbt.Config, bool) {
	cfg, err := vbt.LoadConfig(ctx, sc.VendorCfg)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|btgaming] config unavailable, request refused: %v", err)
		return cfg, false
	}
	if !cfg.IPAllowed(middleware.IPFrom(ctx)) || !vbt.AuthOK(cfg.Md5Key, vendorhttp.Body(ctx), req.AuthCode) {
		return cfg, false
	}
	return cfg, true
}

// currencyOK compares the request currency with the player's wallet currency; USD and USDT are one. With no
// wallet currency known there is nothing to compare.
func currencyOK(reqCcy, walletCcy string) bool {
	r, w := currency.Normalize(reqCcy), currency.Normalize(walletCcy)
	if w == "" || r == w {
		return true
	}
	return currency.IsUsdLike(r) && currency.IsUsdLike(w)
}

func GetUserBalance(ctx context.Context, sc *svc.ServiceContext, req *types.BtgamingReq) any {
	if _, ok2 := authorize(ctx, sc, req); !ok2 {
		return denied
	}
	if req.Username == "" {
		return fail(codeBadParams, "Bad format parameters (username)")
	}
	b, err := sc.Flow.BalanceOf(ctx, vbt.Code, req.Username, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|btgaming|u=%s|k=%s] get_user_balance failed: %v", req.Username, req.TranID, err)
		return fail(codeBadParams, "Bad format parameters (username)")
	}
	if !currencyOK(req.Currency, b.Currency) {
		return fail(codeBadParams, "Bad format parameters (currency)")
	}
	return ok(req.TranID, req.Currency, b.Yuan)
}

type transfer struct {
	sc     *svc.ServiceContext
	f      *walletflow.Flow
	req    *types.BtgamingReq
	td     transDetails
	amount float64
	tag    string
}

func Transfer(ctx context.Context, sc *svc.ServiceContext, req *types.BtgamingReq) any {
	if _, ok2 := authorize(ctx, sc, req); !ok2 {
		return denied
	}
	var td transDetails
	_ = json.Unmarshal([]byte(req.TransDetails), &td)
	if req.Username == "" || td.OrderID == "" {
		return fail(codeBadParams, "Bad format parameters (trans_details)")
	}
	amount, _ := strconv.ParseFloat(strings.TrimSpace(req.Amount), 64)
	t := &transfer{sc: sc, f: sc.Flow, req: req, td: td, amount: amount, tag: "[cb|btgaming|u=" + req.Username + "|k=" + td.OrderID + "]"}

	// The player and the currency are checked before any money moves (start must not answer 5105).
	b, err := t.f.BalanceOf(ctx, vbt.Code, req.Username, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("%s transfer: player lookup failed: %v", t.tag, err)
		return fail(codeBadParams, "Bad format parameters (username)")
	}
	if !currencyOK(req.Currency, b.Currency) {
		return fail(codeBadParams, "Bad format parameters (currency)")
	}

	var out any
	_, err = sc.Callback.Run(ctx, callback.Event{Vendor: vbt.Code, Account: req.Username}, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		switch req.TransferType {
		case "start":
			out = t.start(ctx, tx)
		case "end":
			out = t.end(ctx, tx)
		case "refund":
			out = t.refund(ctx, tx)
		case "reward":
			out = t.reward(ctx, tx)
		default:
			out = fail(codeBadParams, "Bad format parameters (transfer_type)")
		}
		return callback.Result{}, nil
	})
	if err != nil {
		return fail(codeSomethingBad, "lock failed")
	}
	return out
}

func (t *transfer) balance(ctx context.Context) float64 {
	b, err := t.f.BalanceOf(ctx, vbt.Code, t.req.Username, "")
	if err != nil {
		return 0
	}
	return b.Yuan
}

// marker finds the record a finished step left ("settle_<order>", "void_<order>").
func (t *transfer) marker(ctx context.Context, key string) *orders.Info {
	o, _ := t.f.Orders().ByTransID(ctx, t.req.Username, key)
	return o
}

// shape gives an audit row BTgaming's form: the game in both fields, no currency, no balance before and no update time. A
// marker row (settle_, void_) is its own order.
func shape(r *orders.Info, game, orderID string) {
	r.Currency, r.GameID, r.GameKey, r.Balance, r.UpdateTime = "", game, game, 0, time.Time{}
	if orderID != "" {
		r.OrderID = orderID
	}
}

// start takes a bet. A start with amount 0 (a free spin) must only ever answer 1000, or the player is locked
// out of the game.
func (t *transfer) start(ctx context.Context, tx *callback.Tx) any {
	r, ln := t.req, t.req.Username
	free := t.amount == 0
	if o, _ := t.f.Orders().ByTransID(ctx, ln, t.td.OrderID); o != nil {
		if free {
			return ok(r.TranID, r.Currency, t.balance(ctx))
		}
		return settled(r.TranID, r.Currency, t.balance(ctx))
	}
	e := callback.Event{Vendor: vbt.Code, Account: ln, Key: t.td.OrderID, OrderKey: t.td.OrderID, RoundID: t.td.RoundID, RoundNo: t.td.RoundID,
		GameKey: r.GameCode, Currency: r.Currency, Amount: money.ToMinor(math.Abs(t.amount)), Request: r, Tolerate: free}
	e.Audit = func(row *orders.Info, _ callback.Result) { shape(row, r.GameCode, "") }
	// If BTgaming never sends the end, the sweeper settles the bet from its history.
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if err := t.sc.BTGQueue.Enqueue(ctx, ln, t.td.OrderID); err != nil {
			logx.WithContext(ctx).Errorf("%s queueing for the settle sweeper failed: %v", t.tag, err)
		}
	}
	res, err := tx.Bet(ctx, e)
	if err != nil {
		if free {
			return ok(r.TranID, r.Currency, t.balance(ctx))
		}
		return fail(codeInsufficient, "Insufficient balance.") // 5105 is forbidden for start
	}
	return ok(r.TranID, r.Currency, res.After.Yuan)
}

// end settles the bet with the gross payout, then confirms the valid turnover BTgaming reports (even 0).
func (t *transfer) end(ctx context.Context, tx *callback.Tx) any {
	r, ln := t.req, t.req.Username
	bet, _ := t.f.Orders().ByTransID(ctx, ln, t.td.OrderID)
	if bet == nil {
		return fail(codeTxnNotExist, "Transaction do not exist.")
	}
	if m := t.marker(ctx, "settle_"+t.td.OrderID); m != nil {
		return settled(r.TranID, r.Currency, money.ToYuan(m.BalanceNew))
	}
	var bf betform
	_ = json.Unmarshal([]byte(r.BetformDetail), &bf)
	game := bet.GameKey
	if game == "" {
		game = r.GameCode
	}
	valid, _ := strconv.ParseFloat(strings.TrimSpace(bf.ValidBet), 64)
	validMinor := money.ToMinor(valid)
	e := callback.Event{Vendor: vbt.Code, Account: ln, Key: "settle_" + t.td.OrderID, OrderKey: t.td.OrderID, RoundID: bet.RoundID, GameKey: game,
		Amount: money.ToMinor(t.amount), Valid: &validMinor, Request: r}
	e.Audit = func(row *orders.Info, _ callback.Result) { shape(row, game, "settle_"+t.td.OrderID) }
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		_ = t.sc.BTGQueue.Dequeue(ctx, ln, t.td.OrderID)
	}
	res, err := tx.Settle(ctx, e)
	if err != nil {
		return fail(codeSomethingBad, "Something wrong.")
	}
	return ok(r.TranID, r.Currency, res.After.Yuan)
}

// refund reverses a start whose end never arrived.
func (t *transfer) refund(ctx context.Context, tx *callback.Tx) any {
	r, ln := t.req, t.req.Username
	bet, _ := t.f.Orders().ByTransID(ctx, ln, t.td.OrderID)
	if bet == nil {
		return fail(codeTxnNotExist, "Transaction do not exist.")
	}
	if m := t.marker(ctx, "void_"+t.td.OrderID); m != nil {
		return settled(r.TranID, r.Currency, money.ToYuan(m.BalanceNew))
	}
	game := bet.GameKey
	if game == "" {
		game = r.GameCode
	}
	// "No refund follows an end", but if a settle record exists, take that payout back first so the stake refund
	// starts from the balance before the settle. The wallet call is all there is to it (no record), and a failure is
	// not the end of the refund.
	// ponytail: the legacy gateway then deleted the settle record from the player's order list; there is no
	// delete here, so it stays (a late repeat of the end would answer 5106).
	if s := t.marker(ctx, "settle_"+t.td.OrderID); s != nil {
		_, _ = tx.Rollback(ctx, callback.Event{Vendor: vbt.Code, Account: ln, OrderKey: t.td.OrderID, GameKey: game, Category: 8, Amount: s.Amount,
			Tolerate: true, NoRow: true})
	}
	e := callback.Event{Vendor: vbt.Code, Account: ln, Key: "void_" + t.td.OrderID, OrderKey: t.td.OrderID, RoundID: bet.RoundID, GameKey: game,
		Currency: r.Currency, Amount: bet.Amount, Request: r}
	e.Audit = func(row *orders.Info, _ callback.Result) {
		shape(row, game, "void_"+t.td.OrderID)
		row.TransType = "void"
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		_ = t.sc.BTGQueue.Dequeue(ctx, ln, t.td.OrderID)
	}
	res, err := tx.Cancel(ctx, e)
	if err != nil {
		return fail(codeSomethingBad, "Something wrong.")
	}
	return ok(r.TranID, r.Currency, res.After.Yuan)
}

// reward pays a bonus that has no start: a zero-stake order settled at once, so it follows the same
// cancel / rollback / valid-turnover paths as any bet.
func (t *transfer) reward(ctx context.Context, tx *callback.Tx) any {
	r, ln := t.req, t.req.Username
	if m := t.marker(ctx, "settle_"+t.td.OrderID); m != nil {
		return settled(r.TranID, r.Currency, money.ToYuan(m.BalanceNew))
	}
	if o, _ := t.f.Orders().ByTransID(ctx, ln, t.td.OrderID); o == nil {
		e := callback.Event{Vendor: vbt.Code, Account: ln, Key: t.td.OrderID, OrderKey: t.td.OrderID, RoundID: t.td.RoundID, RoundNo: t.td.RoundID,
			GameKey: r.GameCode, Currency: r.Currency, Request: r}
		e.Audit = func(row *orders.Info, _ callback.Result) { shape(row, r.GameCode, "") }
		if _, err := tx.Bet(ctx, e); err != nil {
			return fail(codeSomethingBad, "Something wrong.")
		}
	}
	// A reward has no turnover: confirm 0 so the round is not left waiting.
	zero := int64(0)
	e := callback.Event{Vendor: vbt.Code, Account: ln, Key: "settle_" + t.td.OrderID, OrderKey: t.td.OrderID, RoundID: t.td.RoundID, GameKey: r.GameCode,
		Amount: money.ToMinor(t.amount), Valid: &zero, Request: r}
	e.Audit = func(row *orders.Info, _ callback.Result) { shape(row, r.GameCode, "settle_"+t.td.OrderID) }
	res, err := tx.Settle(ctx, e)
	if err != nil {
		return fail(codeSomethingBad, "Something wrong.")
	}
	return ok(r.TranID, r.Currency, res.After.Yuan)
}
