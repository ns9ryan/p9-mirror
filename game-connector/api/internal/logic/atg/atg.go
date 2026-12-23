// Package atg holds the logic behind ATG's Seamless V2 wallet callbacks.
//
// ATG signs and encrypts every call and wants its own reply shape, always HTTP 200:
// {"status":"success","data":{...}} or {"status":"fail","data":{"message":"..."}}.
package atg

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vatg "oa.98ent.com/p9/game-connector/pkg/vendors/atg"

	"github.com/zeromicro/go-zero/core/logx"
)

type reply struct {
	Status string `json:"status"`
	Data   any    `json:"data"`
}

func fail(msg string) reply {
	return reply{Status: "fail", Data: map[string]string{"message": msg}}
}

// BadBody is what ATG gets for an unreadable body.
var BadBody = fail("missing data")

func balanceReply(bal float64) reply {
	return reply{Status: "success", Data: map[string]float64{"balance": money.FloorBal(bal, 2)}}
}

func moneyReply(oldBal, newBal float64) reply {
	return reply{Status: "success", Data: map[string]float64{"balanceOld": money.FloorBal(oldBal, 2), "balance": money.FloorBal(newBal, 2)}}
}

// replayOf answers a repeated call with the balances stored from the first one.
func replayOf(o *orders.Info) reply {
	return moneyReply(money.ToYuan(o.Balance), money.ToYuan(o.BalanceNew))
}

type payload struct {
	UUID     string  `json:"uuid"`
	BetID    string  `json:"betId"`
	GameCode string  `json:"gameCode"`
	Username string  `json:"username"`
	Amount   float64 `json:"amount"`
}

// open checks the headers and signature of a callback and decrypts its payload.
func open(ctx context.Context, sc *svc.ServiceContext, env *types.AtgEnvelope) (*payload, *reply) {
	cfg, err := vendorcfg.Load[vatg.Config](ctx, sc.VendorCfg, vatg.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|atg] config unavailable: %v", err)
		r := fail("atg not configured")
		return nil, &r
	}
	token, ts := vendorhttp.Header(ctx, "token"), vendorhttp.Header(ctx, "timestamp")
	bad := func(msg string) (*payload, *reply) { r := fail(msg); return nil, &r }
	if token == "" || ts == "" {
		return bad("missing token or timestamp")
	}
	exp, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return bad("invalid timestamp")
	}
	if time.Now().Unix() >= exp { // the timestamp is the call's expiry
		return bad("timestamp expired")
	}
	if env.Data == "" {
		return bad("missing data")
	}
	if !vatg.VerifyToken(cfg.Operator, ts, env.Data, token) {
		return bad("invalid token")
	}
	plain, err := vatg.Decrypt(env.Data, cfg.APIKey, cfg.Operator)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|atg] decrypt failed: %v", err)
		return bad("decrypt failed")
	}
	var p payload
	if err := json.Unmarshal(plain, &p); err != nil {
		return bad("invalid payload")
	}
	return &p, nil
}

func Balance(ctx context.Context, sc *svc.ServiceContext, env *types.AtgEnvelope) any {
	p, bad := open(ctx, sc, env)
	if bad != nil {
		return *bad
	}
	if p.Username == "" {
		return fail("invalid payload")
	}
	bal, err := sc.Flow.BalanceOf(ctx, vatg.Code, p.Username, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|atg|u=%s] balance failed: %v", p.Username, err)
		return fail("user not found")
	}
	return balanceReply(bal.Yuan)
}

// refusal is an answer a hook gives instead of moving money.
type refusal struct{ r reply }

func (r refusal) Error() string { return "refused" }

// answer turns what the Processor returned into ATG's reply; wallet is the message when the wallet call itself failed.
func answer(err error, wallet string) reply {
	var rf refusal
	switch {
	case errors.As(err, &rf):
		return rf.r
	case errors.Is(err, callback.ErrNoPlayer):
		return fail("user not found")
	case errors.Is(err, callback.ErrLock):
		return fail("internal error")
	}
	return fail(wallet)
}

// floored is a balance as ATG shows it and as the audit row keeps it.
func floored(y float64) float64 { return money.FloorBal(y, 2) }

// Betting debits a bet.
func Betting(ctx context.Context, sc *svc.ServiceContext, env *types.AtgEnvelope) any {
	p, bad := open(ctx, sc, env)
	if bad != nil {
		return *bad
	}
	if p.Username == "" || p.BetID == "" || p.GameCode == "" || p.Amount <= 0 {
		return fail("invalid parameter")
	}
	var oldBal float64
	e := callback.Event{Vendor: vatg.Code, Account: p.Username, Key: p.BetID, OrderKey: p.BetID, RoundID: p.BetID, RoundNo: p.BetID, GameKey: p.GameCode,
		Amount: money.ToMinor(p.Amount), Request: p, FastDuplicate: true}
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		bal, err := sc.Flow.BalanceOf(ctx, vatg.Code, p.Username, "")
		if err != nil {
			return refusal{fail("user not found")}
		}
		if bal.Yuan < p.Amount {
			return refusal{fail("insufficient balance")}
		}
		oldBal = floored(bal.Yuan)
		return nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.GameID, row.Balance, row.BalanceNew = p.GameCode, money.ToMinor(oldBal), money.ToMinor(floored(res.After.Yuan))
	}
	e.Response = func(res callback.Result) any { return moneyReply(oldBal, res.After.Yuan) }
	res, err := sc.Callback.Bet(ctx, e)
	switch {
	case err != nil:
		wallet := "bet failed"
		if errors.Is(err, callback.ErrInsufficient) || strings.Contains(strings.ToLower(callback.Reason(err)), "insufficient") {
			wallet = "insufficient balance"
		}
		return answer(err, wallet)
	case res.Duplicate:
		return replayOf(res.Row)
	}
	return res.Body
}

func gameOf(p *payload, bet *orders.Info) string {
	if p.GameCode != "" || bet == nil {
		return p.GameCode
	}
	if bet.GameID != "" {
		return bet.GameID
	}
	return bet.GameKey
}

// Settlement pays a bet.
func Settlement(ctx context.Context, sc *svc.ServiceContext, env *types.AtgEnvelope) any {
	p, bad := open(ctx, sc, env)
	if bad != nil {
		return *bad
	}
	if p.Username == "" || p.BetID == "" {
		return fail("invalid parameter")
	}
	var bet *orders.Info
	var game string
	acked := false // a bet we never saw with nothing to pay: acknowledged without moving money
	e := callback.Event{Vendor: vatg.Code, Account: p.Username, Key: "settle_" + p.BetID, OrderKey: p.BetID, RoundID: p.BetID,
		Amount: money.ToMinor(p.Amount), Request: p, FastDuplicate: true, ReadBalance: true, BalanceOptional: true}
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		bet, _ = sc.Flow.Orders().ByTransID(ctx, p.Username, p.BetID)
		if game = gameOf(p, bet); game == "" {
			return refusal{fail("invalid gameCode")}
		}
		return nil
	}
	e.BeforeMoney = func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
		acked = bet == nil && p.Amount == 0
		return callback.Fill{GameKey: game, Skip: acked}, nil
	}
	// oldBal is the balance before the call; when it could not be read it is worked back from the balance after
	oldBal := func(res callback.Result) float64 {
		if res.Before == (walletflow.Balance{}) {
			if acked {
				return 0
			}
			return floored(floored(res.After.Yuan) - p.Amount)
		}
		return floored(res.Before.Yuan)
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.GameID, row.Balance, row.LastIntTransId = game, money.ToMinor(oldBal(res)), ""
		row.BalanceNew = money.ToMinor(floored(res.After.Yuan))
		if acked {
			row.Amount, row.WalletLogId = 0, ""
		}
	}
	e.Response = func(res callback.Result) any { return moneyReply(oldBal(res), res.After.Yuan) }
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if acked {
			return
		}
		if err := sc.ATGQueue.Enqueue(ctx, p.Username, p.BetID); err != nil {
			logx.WithContext(ctx).Errorf("[cb|atg|u=%s|k=%s] queueing for the valid-turnover sweeper failed: %v", p.Username, p.BetID, err)
		}
	}
	res, err := sc.Callback.Settle(ctx, e)
	switch {
	case err != nil:
		return answer(err, "settlement failed")
	case res.Duplicate:
		return replayOf(res.Row)
	}
	return res.Body
}

// Refund returns a bet.
func Refund(ctx context.Context, sc *svc.ServiceContext, env *types.AtgEnvelope) any {
	p, bad := open(ctx, sc, env)
	if bad != nil {
		return *bad
	}
	if p.Username == "" || p.BetID == "" {
		return fail("invalid parameter")
	}
	var bet *orders.Info
	var game string
	var amount float64
	e := callback.Event{Vendor: vatg.Code, Account: p.Username, Key: "refund_" + p.BetID, OrderKey: p.BetID, RoundID: p.BetID,
		Request: p, FastDuplicate: true, ReadBalance: true, BalanceOptional: true}
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		if o, _ := sc.Flow.Orders().ByTransID(ctx, p.Username, "settle_"+p.BetID); o != nil { // already settled: nothing to return
			return refusal{replayOf(o)}
		}
		bet, _ = sc.Flow.Orders().ByTransID(ctx, p.Username, p.BetID)
		game, amount = gameOf(p, bet), p.Amount
		if bet != nil && amount <= 0 {
			amount = money.ToYuan(bet.Amount)
		}
		if game == "" {
			return refusal{fail("invalid gameCode")}
		}
		return nil
	}
	e.BeforeMoney = func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
		a := money.ToMinor(amount)
		return callback.Fill{GameKey: game, Amount: &a, Skip: bet == nil}, nil // a refund of a bet we never saw moves no money
	}
	oldBal := func(res callback.Result) float64 {
		if res.Before == (walletflow.Balance{}) {
			return 0
		}
		return floored(res.Before.Yuan)
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.GameID, row.TransType, row.Balance, row.LastIntTransId = game, "refund", money.ToMinor(oldBal(res)), ""
		row.BalanceNew = money.ToMinor(floored(res.After.Yuan))
		if bet == nil {
			row.RoundID, row.GameKey, row.Amount, row.WalletLogId = "", "", 0, ""
		}
	}
	e.Response = func(res callback.Result) any {
		if bet == nil {
			return moneyReply(oldBal(res), oldBal(res))
		}
		return moneyReply(oldBal(res), res.After.Yuan)
	}
	res, err := sc.Callback.Cancel(ctx, e)
	switch {
	case err != nil:
		return answer(err, "refund failed")
	case res.Duplicate:
		return replayOf(res.Row)
	}
	return res.Body
}
