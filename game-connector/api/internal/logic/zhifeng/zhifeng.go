// Package zhifeng holds the logic behind Zhifeng's callbacks: the wallet calls (this file) and the sports calls
// (sports.go). It is a port of the legacy handlers, call for call.
//
// Every answer is HTTP 200 {"traceId","status"[,"data"]}. A call is identified by its transactionId: the order
// list keeps one record per call under that id, and a call that comes again is answered with the current balance
// and moves nothing. A bet's wallet order is named by its betId (the record's order id).
//
// Every record keeps the balance before and after the call, because a rollback gives back what a round cost: the
// balance before the round's first record minus the balance after its last.
package zhifeng

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vzf "oa.98ent.com/p9/game-connector/pkg/vendors/zhifeng"

	"github.com/zeromicro/go-zero/core/logx"
)

// Zhifeng status codes.
const (
	scOK            = "SC_OK"
	scInvalid       = "SC_INVALID_REQUEST"
	scBadSignature  = "SC_INVALID_SIGNATURE"
	scNoUser        = "SC_USER_NOT_EXISTS"
	scWrongCurrency = "SC_WRONG_CURRENCY"
	scNoFunds       = "SC_INSUFFICIENT_FUNDS"
	scNoTransaction = "SC_TRANSACTION_NOT_EXISTS"
	scUnknown       = "SC_UNKNOWN_ERROR"
)

type resData struct {
	Username  string  `json:"username"`
	Currency  string  `json:"currency"`
	Balance   float64 `json:"balance"`
	Timestamp int64   `json:"timestamp"`
}

type res struct {
	TraceID string   `json:"traceId"`
	Status  string   `json:"status"`
	Data    *resData `json:"data,omitempty"`
}

// BadBody is what a request that cannot be read gets.
var BadBody = res{Status: scInvalid}

// The request bodies. Field order and tags are the legacy ones: the signature of every call but bet_credit is
// taken over the body as these structs marshal it.
type (
	balanceReq struct {
		TraceID  string `json:"traceId"`
		Username string `json:"username"`
		Currency string `json:"currency"`
		Token    string `json:"token"`
	}
	betReq struct {
		TraceID               string  `json:"traceId"`
		Username              string  `json:"username"`
		TransactionID         string  `json:"transactionId"`
		BetID                 string  `json:"betId"`
		ExternalTransactionID string  `json:"externalTransactionId"`
		Amount                float64 `json:"amount"`
		Currency              string  `json:"currency"`
		Token                 string  `json:"token"`
		GameCode              string  `json:"gameCode"`
		RoundID               string  `json:"roundId"`
		Timestamp             int64   `json:"timestamp"`
	}
	betResultReq struct {
		TraceID               string  `json:"traceId"`
		Username              string  `json:"username"`
		TransactionID         string  `json:"transactionId"`
		BetID                 string  `json:"betId"`
		ExternalTransactionID string  `json:"externalTransactionId"`
		RoundID               string  `json:"roundId"`
		BetAmount             float64 `json:"betAmount"`
		WinAmount             float64 `json:"winAmount"`
		EffectiveTurnover     float64 `json:"effectiveTurnover"`
		WinLoss               float64 `json:"winLoss"`
		JackpotAmount         float64 `json:"jackpotAmount"`
		ResultType            string  `json:"resultType"` // WIN, BET_WIN, BET_LOSE, LOSE, END
		IsFreespin            int     `json:"isFreespin"`
		IsEndRound            int     `json:"isEndRound"`
		Currency              string  `json:"currency"`
		Token                 string  `json:"token"`
		GameCode              string  `json:"gameCode"`
		BetTime               int64   `json:"betTime"`
		SettledTime           int64   `json:"settledTime"`
	}
	rollbackReq struct {
		TraceID               string `json:"traceId"`
		TransactionID         string `json:"transactionId"`
		BetID                 string `json:"betId"`
		ExternalTransactionID string `json:"externalTransactionId"`
		RoundID               string `json:"roundId"`
		GameCode              string `json:"gameCode"`
		Username              string `json:"username"`
		Currency              string `json:"currency"`
		Timestamp             int64  `json:"timestamp"`
	}
	adjustmentReq struct {
		TraceID               string  `json:"traceId"`
		Username              string  `json:"username"`
		TransactionID         string  `json:"transactionId"`
		ExternalTransactionID string  `json:"externalTransactionId"`
		RoundID               string  `json:"roundId"`
		Amount                float64 `json:"amount"` // positive adds to the balance, negative takes
		Currency              string  `json:"currency"`
		GameCode              string  `json:"gameCode"`
		Timestamp             int64   `json:"timestamp"`
	}
	betDebitReq struct {
		TraceID       string  `json:"traceId"`
		Username      string  `json:"username"`
		TransactionID string  `json:"transactionId"`
		RoundID       string  `json:"roundId"`
		TakeAll       *int    `json:"takeAll,omitempty"` // 1 = take the whole balance
		Amount        float64 `json:"amount"`
		Currency      string  `json:"currency"`
		GameCode      string  `json:"gameCode"`
		Token         string  `json:"token"`
		Timestamp     int64   `json:"timestamp"`
	}
	betCreditReq struct {
		TraceID           string  `json:"traceId"`
		Username          string  `json:"username"`
		TransactionID     string  `json:"transactionId"`
		BetID             string  `json:"betId"`
		RoundID           string  `json:"roundId"`
		IsRefund          *int    `json:"isRefund,omitempty"`
		Amount            float64 `json:"amount"`
		BetAmount         float64 `json:"betAmount"`
		WinAmount         float64 `json:"winAmount"`
		EffectiveTurnover float64 `json:"effectiveTurnover"`
		WinLoss           float64 `json:"winLoss"`
		JackpotAmount     float64 `json:"jackpotAmount"`
		Currency          string  `json:"currency"`
		Token             string  `json:"token"`
		GameCode          string  `json:"gameCode"`
		BetTime           int64   `json:"betTime"`
		SettledTime       int64   `json:"settledTime"`
		Timestamp         int64   `json:"timestamp"`
	}
)

// ---- common ---------------------------------------------------------------------------------------

type call struct {
	sc    *svc.ServiceContext
	f     *walletflow.Flow
	trace string
	user  string
	ccy   string
	key   string // what the log names the call by
	req   any    // the decoded body, kept in the audit row
}

func (c *call) fail(status string) any { return res{TraceID: c.trace, Status: status} }

func (c *call) ok(yuan float64) any {
	return res{TraceID: c.trace, Status: scOK, Data: &resData{Username: c.user, Currency: c.ccy, Balance: yuan, Timestamp: time.Now().UnixMilli()}}
}

func (c *call) tag() string { return "[cb|zhifeng|u=" + c.user + "|k=" + c.key + "]" }

// decode reads the body into T and checks X-Signature. rawSign checks it over the bytes as they came (bet_credit);
// otherwise over the body as T marshals it, which is what the legacy gateway checked. It returns the answer to give
// when the call is refused.
func decode[T any](ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq, rawSign bool) (*T, any) {
	body := vendorhttp.Body(ctx)
	var p T
	if err := json.Unmarshal(body, &p); err != nil {
		logx.WithContext(ctx).Errorf("[cb|zhifeng] bad body: %v", err)
		return nil, res{TraceID: req.TraceId, Status: scInvalid}
	}
	cfg, err := vendorcfg.Load[vzf.Config](ctx, sc.VendorCfg, vzf.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|zhifeng] no config: %v", err)
		return nil, res{TraceID: req.TraceId, Status: scUnknown}
	}
	signed := body
	if !rawSign {
		if signed, err = json.Marshal(p); err != nil {
			return nil, res{TraceID: req.TraceId, Status: scUnknown}
		}
	}
	if !vzf.SignatureOK(signed, cfg.ApiSecret, vendorhttp.Header(ctx, "X-Signature")) {
		logx.WithContext(ctx).Errorf("[cb|zhifeng] trace %s: bad signature", req.TraceId)
		return nil, res{TraceID: req.TraceId, Status: scBadSignature}
	}
	return &p, nil
}

func newCall(sc *svc.ServiceContext, trace, user, ccy, key string, req any) *call {
	return &call{sc: sc, f: sc.Flow, trace: trace, user: user, ccy: ccy, key: key, req: req}
}

// locked runs fn under the player's wallet lock.
func (c *call) locked(ctx context.Context, fn func(ctx context.Context) any) any {
	var out any
	err := c.f.WithUser(ctx, walletflow.ParseUsername(c.user), func(ctx context.Context) error { out = fn(ctx); return nil })
	if err != nil {
		logx.WithContext(ctx).Errorf("%s lock failed: %v", c.tag(), err)
		return c.fail(scUnknown)
	}
	return out
}

// balance is the player's balance; an error means the player is not known to the wallet.
func (c *call) balance(ctx context.Context) (*walletflow.Balance, error) {
	b, err := c.f.BalanceOf(ctx, vzf.Code, c.user, vzf.Currency)
	if err != nil {
		return nil, err
	}
	if b.Code != int32(wallet.Code_SUCCESS) {
		return nil, errors.New("balance: " + b.Msg)
	}
	return b, nil
}

// seen reports whether the call's transactionId was handled before.
func (c *call) seen(ctx context.Context, transID string) bool {
	o, _ := c.f.Orders().ByTransID(ctx, c.user, transID)
	return o != nil
}

func (c *call) byOrder(ctx context.Context, orderID string) *orders.Info {
	if orderID == "" {
		return nil
	}
	o, _ := c.f.Orders().LastByOrderID(ctx, c.user, orderID)
	return o
}

func (c *call) byRound(ctx context.Context, roundID string) *orders.Info {
	if roundID == "" {
		return nil
	}
	o, _ := c.f.Orders().LastByRoundID(ctx, c.user, roundID)
	return o
}

func (c *call) failed(ctx context.Context, roundID, transID, reason string) {
	c.f.Orders().Failed(ctx, &orders.Info{IntTransId: c.sc.ID.String(), UserID: c.user, RoundID: roundID, TransId: transID}, c.req, reason)
}

// save records a handled call. before and after are the balances around it.
func (c *call) save(ctx context.Context, o *orders.Info, before float64, after *walletflow.Balance) {
	now := time.Now()
	o.UserID, o.Currency, o.CreateTime, o.UpdateTime = c.user, c.ccy, now, now
	o.Balance, o.BalanceNew = money.ToMinor(before), money.ToMinor(before)
	if after != nil {
		o.BalanceNew = after.Minor
		if after.OrderID > 0 {
			o.WalletLogId = strconv.FormatInt(after.OrderID, 10)
		}
	}
	o.IntTransId = c.sc.ID.String()
	c.f.Orders().Save(ctx, o, c.req, nil, "")
}

func atMs(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// confirmValid records a settled bet's valid turnover: what Zhifeng sent, else the stake for slot, fishing and
// category 2 games, else 0 (the legacy fallback). A failure is only logged.
func (c *call) confirmValid(ctx context.Context, game, orderKey string, turnover, stake float64) {
	valid := turnover
	if valid <= 0 {
		valid = 0
		if c.sc.Catalog != nil && stake > 0 {
			if cat, err := c.sc.Catalog.GameCat(ctx, game, vzf.Code); err == nil && (cat == 2 || cat == 3 || cat == 10) {
				valid = stake
			}
		}
	}
	if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vzf.Code, Username: c.user, GameKey: game, OrderKey: orderKey, Valid: valid, BetCap: stake}); err != nil {
		logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", c.tag(), err)
	}
}

func alreadySettled(err error) bool {
	var be *wallet.BizError
	return errors.As(err, &be) && be.Code == wallet.Code_INVALID_ORDER_STATUS
}

// ---- /wallet/balance ------------------------------------------------------------------------------

func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[balanceReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, "", p)
	b, err := c.balance(ctx)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s balance: %v", c.tag(), err)
		return c.fail(scNoUser)
	}
	if p.Currency != vzf.Currency {
		return c.fail(scWrongCurrency)
	}
	return c.ok(b.Yuan)
}

// ---- /wallet/bet ----------------------------------------------------------------------------------

func Bet(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[betReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.BetID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		if before.Yuan < p.Amount {
			return c.fail(scNoFunds)
		}
		after, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.BetID,
			RoundNo: p.RoundID, Currency: p.Currency, Amount: p.Amount, At: atMs(p.Timestamp)})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s bet failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "CreateOrder failed: "+err.Error())
			return c.fail(scUnknown)
		}
		c.save(ctx, &orders.Info{TransId: p.TransactionID, OrderID: p.BetID, RoundID: p.RoundID, Amount: money.ToMinor(p.Amount), TransType: "bet",
			GameKey: p.GameCode, Status: orders.StatusOpen}, before.Yuan, after)
		return c.ok(after.Yuan)
	})
}

// ---- /wallet/bet_result ---------------------------------------------------------------------------

// BetResult settles a bet. END closes it with no payout. BET_WIN and BET_LOSE are a bet and its result in one call:
// the bet is opened here when no bet call came first. A second win on a bet that is already settled is paid as a
// credit of its own (the legacy gateway paid it with a negative stake).
func BetResult(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[betResultReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.BetID, p)
	betAndResult := p.ResultType == "BET_WIN" || p.ResultType == "BET_LOSE"
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		bet := c.byOrder(ctx, p.BetID)
		if bet == nil && !betAndResult {
			return c.fail(scNoTransaction)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		record := &orders.Info{TransId: p.TransactionID, OrderID: p.BetID, RoundID: p.RoundID, Amount: money.ToMinor(p.BetAmount), TransType: "settle",
			GameKey: p.GameCode, Status: orders.StatusSettled}
		settle := walletflow.SettleIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.BetID, Currency: p.Currency}

		if p.ResultType == "END" {
			// Only close the bet: nothing is paid, and a failure (the bet is closed already) changes nothing.
			after, err := c.f.Settle(ctx, settle)
			if err != nil {
				logx.WithContext(ctx).Infof("%s END: settle failed (ignored): %v", c.tag(), err)
				after = nil
			}
			c.save(ctx, record, before.Yuan, after)
			c.confirmValid(ctx, p.GameCode, p.BetID, p.EffectiveTurnover, p.BetAmount)
			if after != nil {
				return c.ok(after.Yuan)
			}
			return c.ok(before.Yuan)
		}

		if betAndResult && bet == nil {
			if before.Yuan < p.BetAmount {
				return c.fail(scNoFunds)
			}
			if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.BetID,
				RoundNo: p.RoundID, Currency: p.Currency, Amount: p.BetAmount, At: atMs(p.BetTime)}); err != nil {
				logx.WithContext(ctx).Errorf("%s bet_result: opening the bet failed: %v", c.tag(), err)
				c.failed(ctx, p.RoundID, p.TransactionID, "CreateOrder failed: "+err.Error())
				return c.fail(scUnknown)
			}
		}
		settle.Payout = p.JackpotAmount + p.WinAmount
		after, err := c.f.Settle(ctx, settle)
		if alreadySettled(err) {
			// Another win on the same bet.
			logx.WithContext(ctx).Infof("%s bet_result: bet already settled, paying %v as a further win", c.tag(), p.WinAmount)
			after, err = c.f.Direct(ctx, walletflow.DirectIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.TransactionID,
				RoundNo: p.RoundID, Currency: p.Currency, Amount: p.WinAmount})
		}
		if err != nil {
			logx.WithContext(ctx).Errorf("%s bet_result failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "SettleOrder failed: "+err.Error())
			return c.fail(scUnknown)
		}
		c.save(ctx, record, before.Yuan, after)
		if (betAndResult && bet == nil) || (bet != nil && (p.ResultType == "WIN" || p.ResultType == "LOSE")) {
			c.confirmValid(ctx, p.GameCode, p.BetID, p.EffectiveTurnover, p.BetAmount)
		}
		return c.ok(after.Yuan)
	})
}

// ---- /wallet/rollback -----------------------------------------------------------------------------

// Rollback undoes a round: the bet is cancelled and the player gets back what the round cost them so far.
func Rollback(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[rollbackReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.BetID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		if c.byOrder(ctx, p.BetID) == nil && c.byRound(ctx, p.RoundID) == nil {
			return c.fail(scNoTransaction)
		}
		first, _ := c.f.Orders().FirstByRoundID(ctx, p.Username, p.RoundID)
		last := c.byRound(ctx, p.RoundID)
		if first == nil || last == nil {
			return c.fail(scNoTransaction)
		}
		refund := money.ToYuan(first.Balance - last.BalanceNew)
		if -refund > before.Yuan {
			return c.fail(scNoFunds)
		}
		after, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.BetID,
			Currency: p.Currency, Refund: refund})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s rollback failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "CancelOrder failed: "+err.Error())
			return c.fail(scUnknown)
		}
		c.save(ctx, &orders.Info{TransId: p.TransactionID, RoundID: p.RoundID, Amount: money.ToMinor(refund), TransType: "cancel",
			GameKey: p.GameCode, Status: orders.StatusCancelled}, before.Yuan, after)
		return c.ok(after.Yuan)
	})
}

// ---- /wallet/adjustment ---------------------------------------------------------------------------

// Adjustment moves money for a round that exists: a positive amount is paid to the player, a negative one taken.
func Adjustment(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[adjustmentReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.TransactionID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		if c.byRound(ctx, p.RoundID) == nil {
			return c.fail(scNoTransaction)
		}
		if before.Yuan+p.Amount <= 0 {
			return c.fail(scNoFunds)
		}
		after, err := c.f.Direct(ctx, walletflow.DirectIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.TransactionID,
			RoundNo: p.RoundID, Currency: p.Currency, Amount: p.Amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s adjustment failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "CreateOrder failed: "+err.Error())
			return c.fail(scInvalid)
		}
		c.save(ctx, &orders.Info{TransId: p.TransactionID, OrderID: p.RoundID, RoundID: p.RoundID, Amount: money.ToMinor(p.Amount), TransType: "bet",
			GameKey: p.GameCode, Status: orders.StatusOpen}, before.Yuan, after)
		return c.ok(after.Yuan)
	})
}

// ---- /wallet/bet_debit, /wallet/bet_credit --------------------------------------------------------

// BetDebit takes a stake, or the whole balance when takeAll is 1. The wallet order is named by the call's traceId
// (the legacy key).
func BetDebit(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[betDebitReq](ctx, sc, req, false)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.TransactionID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		if c.seen(ctx, p.TransactionID) {
			return c.ok(before.Yuan)
		}
		amount := p.Amount
		if p.TakeAll != nil && *p.TakeAll == 1 {
			amount = before.Yuan
		} else if before.Yuan < p.Amount {
			return c.fail(scNoFunds)
		}
		after, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.TraceID,
			RoundNo: p.RoundID, Currency: p.Currency, Amount: amount, At: atMs(p.Timestamp)})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s bet_debit failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "CreateOrder failed: "+err.Error())
			return c.fail(scInvalid)
		}
		c.save(ctx, &orders.Info{TransId: p.TransactionID, OrderID: p.TraceID, RoundID: p.RoundID, Amount: money.ToMinor(amount), TransType: "bet",
			GameKey: p.GameCode, Status: orders.StatusOpen}, before.Yuan, after)
		return c.ok(after.Yuan)
	})
}

// BetCredit pays a bet out and closes it. Its signature is checked over the body as it came. Like the legacy
// gateway it keeps no answer for a resend: a second call finds the bet closed and is refused.
func BetCredit(ctx context.Context, sc *svc.ServiceContext, req *types.ZhifengReq) any {
	p, refused := decode[betCreditReq](ctx, sc, req, true)
	if refused != nil {
		return refused
	}
	c := newCall(sc, p.TraceID, p.Username, p.Currency, p.BetID, p)
	return c.locked(ctx, func(ctx context.Context) any {
		before, err := c.balance(ctx)
		if err != nil {
			return c.fail(scNoUser)
		}
		if p.Currency != vzf.Currency {
			return c.fail(scWrongCurrency)
		}
		after, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vzf.Code, Username: p.Username, GameKey: p.GameCode, OrderKey: p.BetID,
			Currency: p.Currency, Payout: p.Amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s bet_credit failed: %v", c.tag(), err)
			c.failed(ctx, p.RoundID, p.TransactionID, "SettleOrder failed: "+err.Error())
			return c.fail(scInvalid)
		}
		c.confirmValid(ctx, p.GameCode, p.BetID, p.EffectiveTurnover, p.BetAmount)
		c.save(ctx, &orders.Info{TransId: p.TransactionID, OrderID: p.TraceID, RoundID: p.RoundID, Amount: money.ToMinor(p.Amount), TransType: "settle",
			GameKey: p.GameCode, Status: orders.StatusSettled}, before.Yuan, after)
		return c.ok(after.Yuan)
	})
}
