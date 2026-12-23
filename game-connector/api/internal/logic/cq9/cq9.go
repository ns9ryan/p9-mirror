// Package cq9 holds the logic behind CQ9's wallet callbacks. Every answer is HTTP 200 {data, status:{code, message, datetime}} and
// every call carries the wtoken header.
//
// A round is one wallet order, keyed by the round id: bet, rollout, takeall and debit open it (a second bet on a round grows it),
// endround / rollin / wins settle it, credit, payoff and amends credit with no bet. Each call is also recorded under CQ9's own
// transaction id (mtcode), which is what a repeat of the call is recognised by and what a refund refers to.
//
// ponytail: the legacy pending-bet queue (the sweeper that settled forgotten rounds) is not ported; the gateway has no sweepers.
package cq9

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vcq9 "oa.98ent.com/p9/game-connector/pkg/vendors/cq9"

	"github.com/zeromicro/go-zero/core/logx"
)

// CQ9 status codes.
const (
	codeSuccess             = "0"
	codeInvalidToken        = "1001"
	codeMethodNotAllowed    = "1002"
	codeInvalidParam        = "1003"
	codeInvalidDatetime     = "1004"
	codeInsufficientBalance = "1005"
	codePlayerNotFound      = "1006"
	codeTransactionNotFound = "1014" // a refund of an unknown transaction
)

// defaultGameKey is the game key used when a call names no game code.
const defaultGameKey = "MT_CQ9"

type status struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Datetime string `json:"datetime"`
}

type response struct {
	Data   any    `json:"data"`
	Status status `json:"status"`
}

func newStatus(code, message string) status {
	return status{Code: code, Message: message, Datetime: time.Now().UTC().Format(time.RFC3339)}
}

func ok(data any) any               { return response{Data: data, Status: newStatus(codeSuccess, "Success")} }
func fail(code, message string) any { return response{Data: nil, Status: newStatus(code, message)} }

// BadBody is what a request that cannot be read gets.
var BadBody any = fail(codeInvalidParam, "Invalid param")

// MethodNotAllowedBody is the answer to a wrong uri or method under /cq9.
func MethodNotAllowedBody() any { return fail(codeMethodNotAllowed, "Method not allowed") }

// walletData is the common answer body: amounts are printed with 4 decimals.
type walletData struct {
	Balance  float64
	Currency string
}

func (d walletData) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf(`{"balance":%.4f,"currency":%q}`, d.Balance, d.Currency)), nil
}

type takeAllData struct {
	Amount   float64
	Balance  float64
	Currency string
}

func (d takeAllData) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf(`{"amount":%.4f,"balance":%.4f,"currency":%q}`, d.Amount, d.Balance, d.Currency)), nil
}

type winsResult struct {
	Success []string `json:"success"`
	Failed  []string `json:"failed"`
}

// ---- JSON request shapes --------------------------------------------------------------------------

type endRoundItem struct {
	MTCode    string  `json:"mtcode"`
	Amount    float64 `json:"amount"`
	EventTime string  `json:"eventtime"`
	ValidBet  float64 `json:"validbet"`
}

type batchBetItem struct {
	MTCode    string  `json:"mtcode"`
	Amount    float64 `json:"amount"`
	RoundID   string  `json:"roundid"`
	EventTime string  `json:"eventtime"`
}

type batchBetRequest struct {
	Account    string         `json:"account"`
	Session    string         `json:"session"`
	GameHall   string         `json:"gamehall"`
	GameCode   string         `json:"gamecode"`
	Genre      string         `json:"genre"`
	Data       []batchBetItem `json:"data"`
	CreateTime string         `json:"createTime"`
}

type refundsItem struct {
	MTCode string `json:"mtcode"`
}

type refundsRequest struct {
	Account string        `json:"account"`
	Data    []refundsItem `json:"data"`
}

type winsItem struct {
	Account string  `json:"account"`
	MTCode  string  `json:"mtcode"`
	RoundID string  `json:"roundid"`
	Amount  float64 `json:"amount"`
}

type winsRequest struct {
	GameHall   string     `json:"gamehall"`
	GameCode   string     `json:"gamecode"`
	Data       []winsItem `json:"data"`
	CreateTime string     `json:"createTime"`
}

type amendItem struct {
	Account string  `json:"account"`
	MTCode  string  `json:"mtcode"`
	RoundID string  `json:"roundid"`
	Amount  float64 `json:"amount"`
	Action  string  `json:"action"` // "credit" | "debit"
}

type amendsRequest struct {
	GameHall string      `json:"gamehall"`
	GameCode string      `json:"gamecode"`
	Data     []amendItem `json:"data"`
}

type amendRequest struct {
	Account  string      `json:"account"`
	GameHall string      `json:"gamehall"`
	GameCode string      `json:"gamecode"`
	Data     []amendItem `json:"data"`
}

// ---- form reading ---------------------------------------------------------------------------------

// form is the fields of a form call: the body first, then the query string (what gin's form binding read).
type form struct {
	ctx  context.Context
	body url.Values
	errs []string
}

func newForm(ctx context.Context) *form {
	v, _ := url.ParseQuery(string(vendorhttp.Body(ctx)))
	return &form{ctx: ctx, body: v}
}

func (f *form) get(name string) string {
	if v := f.body.Get(name); v != "" {
		return v
	}
	return vendorhttp.Query(f.ctx, name)
}

// text reads a field; a required one that is empty is a validation error, worded as gin worded it.
func (f *form) text(obj, field, name string, required bool) string {
	v := f.get(name)
	if required && v == "" {
		f.errs = append(f.errs, fmt.Sprintf("Key: '%s.%s' Error:Field validation for '%s' failed on the 'required' tag", obj, field, field))
	}
	return v
}

// float reads a number: an empty field is 0. A required one must not be 0.
func (f *form) float(obj, field, name string, required bool) float64 {
	s := f.get(name)
	var v float64
	if s != "" {
		var err error
		if v, err = strconv.ParseFloat(s, 64); err != nil {
			f.errs = append(f.errs, err.Error())
			return 0
		}
	}
	if required && v == 0 {
		f.errs = append(f.errs, fmt.Sprintf("Key: '%s.%s' Error:Field validation for '%s' failed on the 'required' tag", obj, field, field))
	}
	return v
}

func (f *form) err() error {
	if len(f.errs) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(f.errs, "\n"))
}

// ---- shared steps ---------------------------------------------------------------------------------

type call struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
}

// start checks the wtoken header. A non-nil answer ends the call.
func start(ctx context.Context, sc *svc.ServiceContext) (*call, any) {
	cfg, err := vendorcfg.Load[vcq9.Config](ctx, sc.VendorCfg, vcq9.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|cq9] config unavailable, request refused: %v", err)
		return nil, fail(codeInvalidToken, "Invalid token")
	}
	if !cfg.TokenOK(vendorhttp.Header(ctx, "wtoken")) {
		return nil, fail(codeInvalidToken, "Invalid token")
	}
	return &call{ctx: ctx, sc: sc, f: sc.Flow}, nil
}

// lockWait is how long a call waits for the player's wallet lock.
const lockWait = 3 * time.Second

// locked runs fn under the player's wallet lock, waiting for it at most lockWait. fn gets the request's own context, not the
// bounded one. false means the lock was not got.
func (c *call) locked(account string, fn func(ctx context.Context) any) (any, bool) {
	var out any
	lctx, cancel := context.WithTimeout(c.ctx, lockWait)
	defer cancel()
	err := c.f.WithUser(lctx, walletflow.ParseUsername(account), func(context.Context) error {
		out = fn(c.ctx)
		return nil
	})
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[cb|cq9|u=%s] lock failed: %v", account, err)
		return nil, false
	}
	return out, true
}

var serviceError = fail(codeInvalidParam, "Service error")

func (c *call) lockedOrFail(account string, fn func(ctx context.Context) any) any {
	if out, ok := c.locked(account, fn); ok {
		return out
	}
	return serviceError
}

func (c *call) balance(ctx context.Context, account string) (*walletflow.Balance, error) {
	return c.f.BalanceOf(ctx, vcq9.WalletCode, account, vcq9.Currency)
}

// failed records a failed wallet call in the audit table only.
func (c *call) failed(account, roundID, transID string, req any, reason string) {
	c.f.Orders().Failed(c.ctx, &orders.Info{UserID: account, RoundID: roundID, TransId: transID, IntTransId: c.sc.ID.String(), CreateTime: time.Now()}, req, reason)
}

// repeat is the earlier record of a transaction (by mtcode), if any.
func (c *call) repeat(ctx context.Context, account, mtcode string) *orders.Info {
	o, _ := c.f.Orders().ByTransID(ctx, account, mtcode)
	return o
}

func respCurrency(s string) string {
	if s == "" {
		return vcq9.Currency
	}
	return s
}

func repeatData(o *orders.Info) walletData {
	return walletData{Balance: money.ToYuan(o.BalanceNew), Currency: respCurrency(o.Currency)}
}

// validEventTime reports whether s is an RFC3339 timestamp (with or without fractional seconds, any offset).
func validEventTime(s string) bool {
	_, err := time.Parse(time.RFC3339Nano, s)
	return err == nil
}

// resolveGameCode is the first non-empty code, else the default game key.
func resolveGameCode(codes ...string) string {
	for _, c := range codes {
		if c != "" {
			return c
		}
	}
	return defaultGameKey
}

func walletLogID(id int64) string { return strconv.FormatInt(id, 10) }

// save records a call under its mtcode.
func (c *call) save(ctx context.Context, o *orders.Info, req, rsp any) {
	o.IntTransId = c.sc.ID.String()
	o.CreateTime = time.Now()
	c.f.Orders().Save(ctx, o, req, rsp, "")
}

// confirmValid confirms the valid bet of a settled round: what the vendor sent, else the stake for slots / fishing games (the
// category decides), else nothing.
func (c *call) confirmValid(ctx context.Context, tag, gameKey, orderKey, account string, vendorValid, stake float64, zeroWhenDeferred bool) {
	valid, confirm := vendorValid, vendorValid > 0
	if !confirm {
		var cat int64
		if c.sc.Catalog != nil {
			cat, _ = c.sc.Catalog.GameCat(ctx, gameKey, vcq9.WalletCode)
		}
		if cat == 3 || cat == 10 || cat == 2 {
			valid, confirm = stake, stake > 0
		}
	}
	if !confirm {
		if !zeroWhenDeferred {
			logx.WithContext(ctx).Infof("%s valid bet deferred", tag)
			return
		}
		valid = 0
	}
	if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vcq9.WalletCode, Username: account, GameKey: gameKey, OrderKey: orderKey, Valid: valid}); err != nil {
		logx.WithContext(ctx).Errorf("%s confirm valid failed: %v", tag, err)
	}
}

// ---- CheckPlayer and Balance ----------------------------------------------------------------------

func accountOK(account string) bool { return account != "" && len(account) <= 36 }

// CheckPlayer answers whether the player exists.
func CheckPlayer(ctx context.Context, sc *svc.ServiceContext, req *types.Cq9AccountReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	if !accountOK(req.Account) {
		return fail(codePlayerNotFound, "Player not found")
	}
	if _, err := c.balance(ctx, req.Account); err != nil {
		return ok(false)
	}
	return ok(true)
}

// Balance answers the player's balance.
func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.Cq9AccountReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	if !accountOK(req.Account) {
		return fail(codePlayerNotFound, "Player not found")
	}
	bal, err := c.balance(ctx, req.Account)
	if err != nil {
		return fail(codePlayerNotFound, "Player not found")
	}
	return ok(walletData{Balance: bal.Yuan, Currency: respCurrency(bal.Currency)})
}

// ---- Bet ------------------------------------------------------------------------------------------

type betRequest struct {
	Account, EventTime, GameHall, GameCode, RoundID, MTCode, Session, Platform string
	Amount                                                                     float64
}

// Bet opens a bet on the round; a bet on a round that already has one (under another mtcode) grows it.
func Bet(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9FormReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	f := newForm(ctx)
	var req betRequest
	req.Account = f.text("BetRequest", "Account", "account", true)
	req.EventTime = f.text("BetRequest", "EventTime", "eventTime", true)
	req.GameHall = f.text("BetRequest", "GameHall", "gamehall", true)
	req.GameCode = f.text("BetRequest", "GameCode", "gamecode", true)
	req.RoundID = f.text("BetRequest", "RoundID", "roundid", true)
	req.Amount = f.float("BetRequest", "Amount", "amount", false) // 0 is a valid amount
	req.MTCode = f.text("BetRequest", "MTCode", "mtcode", true)
	if err := f.err(); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	if f.body.Get("amount") == "" || req.Amount < 0 {
		return fail(codeInvalidParam, "Amount must be positive")
	}
	if !validEventTime(req.EventTime) {
		return fail(codeInvalidDatetime, "Invalid datetime")
	}
	return c.lockedOrFail(req.Account, func(ctx context.Context) any {
		if cached := c.repeat(ctx, req.Account, req.MTCode); cached != nil {
			return ok(repeatData(cached))
		}
		bal, err := c.balance(ctx, req.Account)
		if err != nil {
			c.failed(req.Account, req.RoundID, req.MTCode, req, "balance query failed: "+err.Error())
			return fail(codePlayerNotFound, "Player not found")
		}
		if bal.Yuan < req.Amount {
			c.failed(req.Account, req.RoundID, req.MTCode, req, "insufficient balance")
			return fail(codeInsufficientBalance, "Insufficient balance")
		}
		gk := resolveGameCode(req.GameCode)
		currency := respCurrency(bal.Currency)

		// a bet on a round that already has one, under another mtcode, is added to that open order
		existing, _ := c.f.Orders().LastByRoundID(ctx, req.Account, req.RoundID)
		if existing != nil && existing.TransId != req.MTCode {
			appended, err := c.f.Append(ctx, walletflow.AppendIn{
				VenCode: vcq9.WalletCode, Username: req.Account, GameKey: gk, OrderKey: req.RoundID, RoundNo: req.RoundID, Currency: vcq9.Currency, Extra: req.Amount,
			})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] bet append failed: %v", req.Account, req.MTCode, err)
				c.failed(req.Account, req.RoundID, req.MTCode, req, "AppendBet failed: "+err.Error())
				return serviceError
			}
			rsp := walletData{Balance: appended.Yuan, Currency: currency}
			// the total across the appends, so the last record's Amount is the round's whole stake at endround
			c.save(ctx, &orders.Info{
				TransId: req.MTCode, OrderID: req.RoundID, RoundID: req.RoundID, UserID: req.Account, Currency: currency,
				Amount: existing.Amount + money.ToMinor(req.Amount), TransType: "bet", GameKey: gk, Balance: bal.Minor, BalanceNew: appended.Minor,
				Status: orders.StatusOpen, LastIntTransId: existing.IntTransId, WalletLogId: walletLogID(appended.OrderID),
			}, req, rsp)
			return ok(rsp)
		}

		created, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vcq9.WalletCode, Username: req.Account, GameKey: gk, OrderKey: req.RoundID, RoundNo: req.RoundID, Currency: vcq9.Currency, Amount: req.Amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] bet create order failed: %v", req.Account, req.MTCode, err)
			c.failed(req.Account, req.RoundID, req.MTCode, req, "CreateOrder failed: "+err.Error())
			return serviceError
		}
		c.enqueue(ctx, req.Account, req.RoundID)
		rsp := walletData{Balance: created.Yuan, Currency: currency}
		c.save(ctx, &orders.Info{
			TransId: req.MTCode, OrderID: req.RoundID, RoundID: req.RoundID, UserID: req.Account, Currency: currency,
			Amount: money.ToMinor(req.Amount), TransType: "bet", GameKey: gk, Balance: bal.Minor, BalanceNew: created.Minor,
			Status: orders.StatusOpen, WalletLogId: walletLogID(created.OrderID),
		}, req, rsp)
		return ok(rsp)
	})
}

// ---- EndRound -------------------------------------------------------------------------------------

type endRoundRequest struct {
	Account, GameHall, GameCode, RoundID, Data, CreateTime string
	FreeTicket                                             bool
}

// EndRound settles the round with the sum of its payout items (one wallet call: the wallet settles an order only once).
func EndRound(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9FormReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	f := newForm(ctx)
	var req endRoundRequest
	req.Account = f.text("EndRoundRequest", "Account", "account", true)
	req.GameHall = f.text("EndRoundRequest", "GameHall", "gamehall", true)
	req.GameCode = f.text("EndRoundRequest", "GameCode", "gamecode", true)
	req.RoundID = f.text("EndRoundRequest", "RoundID", "roundid", true)
	req.Data = f.text("EndRoundRequest", "Data", "data", true)
	req.CreateTime = f.text("EndRoundRequest", "CreateTime", "createTime", true)
	if v := f.get("freeticket"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			f.errs = append(f.errs, err.Error())
		}
		req.FreeTicket = b
	}
	if err := f.err(); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	if !validEventTime(req.CreateTime) {
		return fail(codeInvalidDatetime, "Invalid datetime")
	}
	var items []endRoundItem
	if err := json.Unmarshal([]byte(req.Data), &items); err != nil {
		return fail(codeInvalidParam, "Invalid data field")
	}
	for _, item := range items {
		if item.Amount < 0 {
			return fail(codeInvalidParam, "Invalid amount")
		}
	}
	// a repeat is recognised by the first item's mtcode
	if len(items) > 0 {
		if cached := c.repeat(ctx, req.Account, items[0].MTCode); cached != nil {
			return ok(repeatData(cached))
		}
	}
	return c.lockedOrFail(req.Account, func(ctx context.Context) any {
		bal, err := c.balance(ctx, req.Account)
		if err != nil {
			c.failed(req.Account, req.RoundID, "", req, "balance query failed: "+err.Error())
			return fail(codePlayerNotFound, "Player not found")
		}
		currency := respCurrency(bal.Currency)
		if len(items) == 0 {
			return ok(walletData{Balance: bal.Yuan, Currency: currency})
		}
		last, _ := c.f.Orders().LastByRoundID(ctx, req.Account, req.RoundID)
		var roundBet float64
		var lastIntTransID, lastGameKey, betOrderKey string
		if last != nil {
			roundBet = money.ToYuan(last.Amount)
			lastIntTransID, lastGameKey, betOrderKey = last.IntTransId, last.GameKey, last.OrderID
		}
		gk := resolveGameCode(req.GameCode, lastGameKey)

		// the items are summed in integer units, so float drift (121.16+48.23 = 169.38999...) cannot creep in
		var payoutUnits, validUnits int64
		for _, item := range items {
			payoutUnits += money.ToMinor(item.Amount)
			validUnits += money.ToMinor(item.ValidBet)
		}
		totalPayout, totalValid := money.ToYuan(payoutUnits), money.ToYuan(validUnits)

		var settled *walletflow.Balance
		if req.FreeTicket && betOrderKey == "" {
			// a free-ticket round has no bet: credit the total, keyed by the first item's mtcode
			creditID := items[0].MTCode
			settled, err = c.f.Direct(ctx, walletflow.DirectIn{VenCode: vcq9.WalletCode, Username: req.Account, GameKey: gk, OrderKey: creditID, RoundNo: req.RoundID, Currency: vcq9.Currency, Amount: totalPayout})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] endround free ticket credit failed: %v", req.Account, creditID, err)
				c.failed(req.Account, req.RoundID, creditID, req, "DirectCredit failed: "+err.Error())
				return serviceError
			}
		} else {
			// the original bet's order key finds the order; without a cached bet (a first retry after a restart) it is the round id
			orderKey := betOrderKey
			if orderKey == "" {
				orderKey = req.RoundID
			}
			settled, err = c.f.Settle(ctx, walletflow.SettleIn{VenCode: vcq9.WalletCode, Username: req.Account, GameKey: gk, OrderKey: orderKey, Currency: vcq9.Currency, Payout: totalPayout})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] endround settle failed: %v", req.Account, orderKey, err)
				c.failed(req.Account, req.RoundID, orderKey, req, "SettleOrder failed: "+err.Error())
				return serviceError
			}
			c.confirmValid(ctx, "[cb|cq9|u="+req.Account+"|k="+orderKey+"] endround", gk, orderKey, req.Account, totalValid, roundBet, true)
		}
		c.dequeue(ctx, req.Account, req.RoundID)
		// one record per payout item, all pointing at the single settle
		for _, item := range items {
			c.save(ctx, &orders.Info{
				TransId: item.MTCode, OrderID: req.RoundID, RoundID: req.RoundID, UserID: req.Account, Currency: currency,
				Amount: money.ToMinor(item.Amount), TransType: "endround", GameKey: gk, Balance: bal.Minor, BalanceNew: settled.Minor,
				Status: orders.StatusSettled, LastIntTransId: lastIntTransID, WalletLogId: walletLogID(settled.OrderID),
			}, req, walletData{Balance: settled.Yuan, Currency: currency})
		}
		return ok(walletData{Balance: settled.Yuan, Currency: currency})
	})
}

// ---- Rollout, TakeAll, Debit: take money for a round ----------------------------------------------

type stakeRequest struct {
	Account, EventTime, GameHall, GameCode, RoundID, MTCode string
	Amount                                                  float64
}

// takeStake is the shared body of rollout, takeall and debit: check the balance, open the round's order for amount (the whole
// balance for takeall), and record it as transType.
func (c *call) takeStake(ctx context.Context, req stakeRequest, req0 any, transType string, whole bool) any {
	gk := resolveGameCode(req.GameCode)
	return c.lockedOrFail(req.Account, func(ctx context.Context) any {
		if cached := c.repeat(ctx, req.Account, req.MTCode); cached != nil {
			if whole {
				return ok(takeAllData{Amount: money.ToYuan(cached.Amount), Balance: money.ToYuan(cached.BalanceNew), Currency: respCurrency(cached.Currency)})
			}
			return ok(repeatData(cached))
		}
		bal, err := c.balance(ctx, req.Account)
		if err != nil {
			c.failed(req.Account, req.RoundID, req.MTCode, req0, "balance query failed: "+err.Error())
			return fail(codePlayerNotFound, "Player not found")
		}
		amount := req.Amount
		if whole {
			amount = bal.Yuan
		} else if bal.Yuan < amount {
			c.failed(req.Account, req.RoundID, req.MTCode, req0, "insufficient balance")
			return fail(codeInsufficientBalance, "Insufficient balance")
		}
		created, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vcq9.WalletCode, Username: req.Account, GameKey: gk, OrderKey: req.RoundID, RoundNo: req.RoundID, Currency: vcq9.Currency, Amount: amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] %s create order failed: %v", req.Account, req.MTCode, transType, err)
			c.failed(req.Account, req.RoundID, req.MTCode, req0, "CreateOrder failed: "+err.Error())
			return serviceError
		}
		currency := respCurrency(bal.Currency)
		c.enqueue(ctx, req.Account, req.RoundID)
		var rsp any = walletData{Balance: created.Yuan, Currency: currency}
		if whole {
			rsp = takeAllData{Amount: amount, Balance: created.Yuan, Currency: currency}
		}
		c.save(ctx, &orders.Info{
			TransId: req.MTCode, OrderID: req.RoundID, RoundID: req.RoundID, UserID: req.Account, Currency: currency,
			Amount: money.ToMinor(amount), TransType: transType, GameKey: gk, Balance: bal.Minor, BalanceNew: created.Minor,
			Status: orders.StatusOpen, WalletLogId: walletLogID(created.OrderID),
		}, req0, rsp)
		return ok(rsp)
	})
}

func readStake(ctx context.Context, obj string, amountRequired, hasAmount bool) (stakeRequest, *form) {
	f := newForm(ctx)
	var r stakeRequest
	r.Account = f.text(obj, "Account", "account", true)
	r.EventTime = f.text(obj, "EventTime", "eventTime", true)
	r.GameHall = f.text(obj, "GameHall", "gamehall", true)
	r.GameCode = f.text(obj, "GameCode", "gamecode", true)
	r.RoundID = f.text(obj, "RoundID", "roundid", true)
	if hasAmount {
		r.Amount = f.float(obj, "Amount", "amount", amountRequired)
	}
	r.MTCode = f.text(obj, "MTCode", "mtcode", true)
	return r, f
}

// Rollout takes part of the balance into a game session.
func Rollout(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9FormReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	req, f := readStake(ctx, "RolloutRequest", true, true)
	if err := f.err(); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	if req.Amount < 0 {
		return fail(codeInvalidParam, "Invalid amount")
	}
	if !validEventTime(req.EventTime) {
		return fail(codeInvalidDatetime, "Invalid datetime")
	}
	return c.takeStake(ctx, req, req, "rollout", false)
}

// TakeAll takes the whole balance into a game session.
func TakeAll(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9FormReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	req, f := readStake(ctx, "TakeAllRequest", false, false)
	if err := f.err(); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	if !validEventTime(req.EventTime) {
		return fail(codeInvalidDatetime, "Invalid datetime")
	}
	return c.takeStake(ctx, req, req, "takeall", true)
}

// Debit is a correction that deducts.
func Debit(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9FormReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	req, f := readStake(ctx, "DebitRequest", true, true)
	if err := f.err(); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	if req.Amount < 0 {
		return fail(codeInvalidParam, "Invalid amount")
	}
	if !validEventTime(req.EventTime) {
		return fail(codeInvalidDatetime, "Invalid datetime")
	}
	return c.takeStake(ctx, req, req, "debit", false)
}

// ---- Rollin ---------------------------------------------------------------------------------------

type rollinRequest struct {
	Account, EventTime, GameHall, GameCode, RoundID, MTCode, CreateTime, GameType, TableID string
	ValidBet, Bet, Win, RoomFee, Amount, Rake                                              float64
}

// Rollin settles the round's game session with Amount.
func Rollin(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9FormReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	f := newForm(ctx)
	const obj = "RollinRequest"
	var req rollinRequest
	req.Account = f.text(obj, "Account", "account", true)
	req.EventTime = f.text(obj, "EventTime", "eventTime", true)
	req.GameHall = f.text(obj, "GameHall", "gamehall", true)
	req.GameCode = f.text(obj, "GameCode", "gamecode", true)
	req.RoundID = f.text(obj, "RoundID", "roundid", true)
	req.ValidBet = f.float(obj, "ValidBet", "validbet", false)
	req.Bet = f.float(obj, "Bet", "bet", false)
	req.Win = f.float(obj, "Win", "win", false)
	req.RoomFee = f.float(obj, "RoomFee", "roomfee", false)
	req.Amount = f.float(obj, "Amount", "amount", false)
	req.MTCode = f.text(obj, "MTCode", "mtcode", true)
	req.CreateTime = f.text(obj, "CreateTime", "createTime", true)
	req.Rake = f.float(obj, "Rake", "rake", false)
	req.GameType = f.text(obj, "GameType", "gametype", true)
	req.TableID = f.text(obj, "TableID", "tableid", false)
	if err := f.err(); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	// 0 is valid for these, so presence (in the body) is what is checked
	for _, name := range []string{"amount", "bet", "win", "rake"} {
		if f.body.Get(name) == "" {
			return fail(codeInvalidParam, "Missing "+name)
		}
	}
	if req.Amount < 0 {
		return fail(codeInvalidParam, "Invalid amount")
	}
	if !validEventTime(req.EventTime) {
		return fail(codeInvalidDatetime, "Invalid datetime")
	}
	return c.lockedOrFail(req.Account, func(ctx context.Context) any {
		if cached := c.repeat(ctx, req.Account, req.MTCode); cached != nil {
			return ok(repeatData(cached))
		}
		bal, err := c.balance(ctx, req.Account)
		if err != nil {
			c.failed(req.Account, req.RoundID, req.MTCode, req, "balance query failed: "+err.Error())
			return fail(codePlayerNotFound, "Player not found")
		}
		last, _ := c.f.Orders().LastByRoundID(ctx, req.Account, req.RoundID)
		var betAmount float64
		var lastIntTransID, lastGameKey, betOrderKey string
		if last != nil {
			betAmount = money.ToYuan(last.Amount)
			lastIntTransID, lastGameKey, betOrderKey = last.IntTransId, last.GameKey, last.OrderID
		}
		gk := resolveGameCode(req.GameCode, lastGameKey)
		orderKey := betOrderKey
		if orderKey == "" {
			orderKey = req.RoundID
		}
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vcq9.WalletCode, Username: req.Account, GameKey: gk, OrderKey: orderKey, Currency: vcq9.Currency, Payout: req.Amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] rollin settle failed: %v", req.Account, orderKey, err)
			c.failed(req.Account, req.RoundID, req.MTCode, req, "SettleOrder failed: "+err.Error())
			return serviceError
		}
		c.confirmValid(ctx, "[cb|cq9|u="+req.Account+"|k="+orderKey+"] rollin", gk, orderKey, req.Account, req.Bet, betAmount, false)
		c.dequeue(ctx, req.Account, req.RoundID)
		currency := respCurrency(bal.Currency)
		rsp := walletData{Balance: settled.Yuan, Currency: currency}
		c.save(ctx, &orders.Info{
			TransId: req.MTCode, OrderID: req.RoundID, RoundID: req.RoundID, UserID: req.Account, Currency: currency,
			Amount: money.ToMinor(req.Amount), TransType: "rollin", GameKey: gk, Balance: bal.Minor, BalanceNew: settled.Minor,
			Status: orders.StatusSettled, LastIntTransId: lastIntTransID, WalletLogId: walletLogID(settled.OrderID),
		}, req, rsp)
		return ok(rsp)
	})
}

// ---- Credit and Payoff: money with no bet ---------------------------------------------------------

// creditMoney is the shared body of credit and payoff: credit the amount, keyed by the mtcode, and record it as transType. roundID
// is the round the order is filed under.
func (c *call) creditMoney(ctx context.Context, account, mtcode, roundID, gameCode string, amount float64, req any, transType string) any {
	gk := resolveGameCode(gameCode)
	return c.lockedOrFail(account, func(ctx context.Context) any {
		if cached := c.repeat(ctx, account, mtcode); cached != nil {
			return ok(repeatData(cached))
		}
		bal, err := c.balance(ctx, account)
		if err != nil {
			c.failed(account, roundID, mtcode, req, "balance query failed: "+err.Error())
			return fail(codePlayerNotFound, "Player not found")
		}
		settled, err := c.f.Direct(ctx, walletflow.DirectIn{VenCode: vcq9.WalletCode, Username: account, GameKey: gk, OrderKey: mtcode, RoundNo: roundID, Currency: vcq9.Currency, Amount: amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] %s direct credit failed: %v", account, mtcode, transType, err)
			c.failed(account, roundID, mtcode, req, "DirectCredit failed: "+err.Error())
			return serviceError
		}
		c.dequeue(ctx, account, roundID)
		currency := respCurrency(bal.Currency)
		rsp := walletData{Balance: settled.Yuan, Currency: currency}
		c.save(ctx, &orders.Info{
			TransId: mtcode, OrderID: roundID, RoundID: roundID, UserID: account, Currency: currency,
			Amount: money.ToMinor(amount), TransType: transType, GameKey: gk, Balance: bal.Minor, BalanceNew: settled.Minor,
			Status: orders.StatusSettled, WalletLogId: walletLogID(settled.OrderID),
		}, req, rsp)
		return ok(rsp)
	})
}

// Credit is a correction that credits.
func Credit(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9FormReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	req, f := readStake(ctx, "CreditRequest", true, true)
	if err := f.err(); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	if req.Amount < 0 {
		return fail(codeInvalidParam, "Invalid amount")
	}
	if !validEventTime(req.EventTime) {
		return fail(codeInvalidDatetime, "Invalid datetime")
	}
	return c.creditMoney(ctx, req.Account, req.MTCode, req.RoundID, req.GameCode, req.Amount, req, "credit")
}

// Payoff credits a promotion reward. It names no round: the mtcode is the round.
func Payoff(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9FormReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	f := newForm(ctx)
	const obj = "PayoffRequest"
	req := stakeRequest{
		Account:   f.text(obj, "Account", "account", true),
		EventTime: f.text(obj, "EventTime", "eventTime", true),
		GameHall:  f.text(obj, "GameHall", "gamehall", false),
		GameCode:  f.text(obj, "GameCode", "gamecode", false),
	}
	req.Amount = f.float(obj, "Amount", "amount", true)
	req.MTCode = f.text(obj, "MTCode", "mtcode", true)
	if err := f.err(); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	if req.Amount < 0 {
		return fail(codeInvalidParam, "Amount must be positive")
	}
	if !validEventTime(req.EventTime) {
		return fail(codeInvalidDatetime, "Invalid datetime")
	}
	return c.creditMoney(ctx, req.Account, req.MTCode, req.MTCode, req.GameCode, req.Amount, req, "payoff")
}

// ---- Refund ---------------------------------------------------------------------------------------

type refundRequest struct{ MTCode, Account string }

// cancelOrig cancels the order a transaction opened and refunds its stake.
func (c *call) cancelOrig(ctx context.Context, account string, orig *orders.Info) (*walletflow.Balance, error) {
	return c.f.Cancel(ctx, walletflow.CancelIn{
		VenCode: vcq9.WalletCode, Username: account, GameKey: resolveGameCode(orig.GameKey), OrderKey: orig.OrderID, Currency: vcq9.Currency, Refund: money.ToYuan(orig.Amount),
	})
}

// Refund cancels a bet, rollout or takeall by its mtcode.
func Refund(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9FormReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	f := newForm(ctx)
	var req refundRequest
	req.MTCode = f.text("RefundRequest", "MTCode", "mtcode", true)
	req.Account = f.text("RefundRequest", "Account", "account", true)
	if err := f.err(); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	return c.lockedOrFail(req.Account, func(ctx context.Context) any {
		orig := c.repeat(ctx, req.Account, req.MTCode)
		if orig == nil {
			return fail(codeTransactionNotFound, "Transaction not found")
		}
		if orig.Status == orders.StatusCancelled {
			return ok(repeatData(orig))
		}
		bal, err := c.balance(ctx, req.Account)
		if err != nil {
			c.failed(req.Account, orig.RoundID, req.MTCode, req, "balance query failed: "+err.Error())
			return fail(codePlayerNotFound, "Player not found")
		}
		cancelled, err := c.cancelOrig(ctx, req.Account, orig)
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] refund cancel failed: %v", req.Account, req.MTCode, err)
			c.failed(req.Account, orig.RoundID, req.MTCode, req, "CancelOrder failed: "+err.Error())
			return serviceError
		}
		currency := respCurrency(bal.Currency)
		rsp := walletData{Balance: cancelled.Yuan, Currency: currency}
		c.save(ctx, &orders.Info{
			TransId: req.MTCode, OrderID: orig.OrderID, RoundID: orig.RoundID, UserID: req.Account, Currency: currency,
			Amount: orig.Amount, TransType: "refund", GameKey: orig.GameKey, Balance: bal.Minor, BalanceNew: cancelled.Minor,
			Status: orders.StatusCancelled, LastIntTransId: orig.IntTransId, WalletLogId: walletLogID(cancelled.OrderID),
		}, req, rsp)
		c.dequeue(ctx, req.Account, orig.RoundID)
		return ok(rsp)
	})
}

// ---- sports batch calls (JSON) --------------------------------------------------------------------

// BatchBets opens one order per item, all or nothing: one failing cancels the ones already opened.
func BatchBets(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9JsonReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	var req batchBetRequest
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	if len(req.Data) == 0 {
		return fail(codeInvalidParam, "Missing data")
	}
	return c.lockedOrFail(req.Account, func(ctx context.Context) any {
		if cached := c.repeat(ctx, req.Account, req.Data[0].MTCode); cached != nil {
			return ok(repeatData(cached))
		}
		bal, err := c.balance(ctx, req.Account)
		if err != nil {
			c.failed(req.Account, "", "", req, "balance query failed: "+err.Error())
			return fail(codePlayerNotFound, "Player not found")
		}
		var total float64
		for _, item := range req.Data {
			total += item.Amount
		}
		if bal.Yuan < total {
			c.failed(req.Account, "", "", req, "insufficient balance")
			return fail(codeInsufficientBalance, "Insufficient balance")
		}
		gk := resolveGameCode(req.GameCode)
		type createdEntry struct {
			mtcode, roundID string
			amount          float64
			order           *walletflow.Balance
		}
		var created []createdEntry
		for _, item := range req.Data {
			order, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vcq9.WalletCode, Username: req.Account, GameKey: gk, OrderKey: item.RoundID, RoundNo: item.RoundID, Currency: vcq9.Currency, Amount: item.Amount})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] batchbets create order failed: %v", req.Account, item.MTCode, err)
				c.failed(req.Account, item.RoundID, item.MTCode, req, "CreateOrder failed: "+err.Error())
				for _, e := range created {
					if _, cerr := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vcq9.WalletCode, Username: req.Account, GameKey: gk, OrderKey: e.roundID, Currency: vcq9.Currency, Refund: e.amount}); cerr != nil {
						logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] batchbets rollback failed: %v", req.Account, e.mtcode, cerr)
					}
				}
				return serviceError
			}
			c.enqueue(ctx, req.Account, item.RoundID)
			created = append(created, createdEntry{mtcode: item.MTCode, roundID: item.RoundID, amount: item.Amount, order: order})
		}
		var finalBalance float64
		var finalMinor int64
		if len(created) > 0 {
			last := created[len(created)-1].order
			finalBalance, finalMinor = last.Yuan, last.Minor
		}
		currency := respCurrency(bal.Currency)
		for _, e := range created {
			c.save(ctx, &orders.Info{
				TransId: e.mtcode, OrderID: e.roundID, RoundID: e.roundID, UserID: req.Account, Currency: currency,
				Amount: money.ToMinor(e.amount), TransType: "bet", GameKey: gk, Balance: bal.Minor, BalanceNew: finalMinor,
				Status: orders.StatusOpen, WalletLogId: walletLogID(e.order.OrderID),
			}, req, nil)
		}
		return ok(walletData{Balance: finalBalance, Currency: currency})
	})
}

// Refunds cancels several bets, all or nothing: one failing puts back the ones already cancelled.
func Refunds(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9JsonReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	var req refundsRequest
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	return c.lockedOrFail(req.Account, func(ctx context.Context) any {
		bal, err := c.balance(ctx, req.Account)
		if err != nil {
			c.failed(req.Account, "", "", req, "balance query failed: "+err.Error())
			return fail(codePlayerNotFound, "Player not found")
		}
		currency := respCurrency(bal.Currency)
		finalBalance := bal.Yuan
		var cancelledThisReq []*orders.Info
		var cancelledMT []string
		for _, item := range req.Data {
			orig := c.repeat(ctx, req.Account, item.MTCode)
			if orig == nil || orig.Status == orders.StatusCancelled {
				continue
			}
			cancelled, err := c.cancelOrig(ctx, req.Account, orig)
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] refunds cancel failed: %v", req.Account, item.MTCode, err)
				c.failed(req.Account, orig.RoundID, item.MTCode, req, "CancelOrder failed: "+err.Error())
				// put back what this batch already cancelled
				for i, e := range cancelledThisReq {
					if _, rerr := c.f.Bet(ctx, walletflow.BetIn{VenCode: vcq9.WalletCode, Username: req.Account, GameKey: resolveGameCode(e.GameKey), OrderKey: e.OrderID, RoundNo: e.RoundID, Currency: vcq9.Currency, Amount: money.ToYuan(e.Amount)}); rerr != nil {
						logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] refunds rollback re-debit failed: %v, manual reconciliation required", req.Account, cancelledMT[i], rerr)
						continue
					}
					e.Status = orders.StatusOpen
					if aerr := c.f.Orders().Add(ctx, e); aerr != nil {
						logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] refunds rollback cache restore failed: %v", req.Account, cancelledMT[i], aerr)
					}
				}
				return serviceError
			}
			finalBalance = cancelled.Yuan
			cancelledThisReq = append(cancelledThisReq, orig)
			cancelledMT = append(cancelledMT, item.MTCode)
			c.save(ctx, &orders.Info{
				TransId: item.MTCode, OrderID: orig.OrderID, RoundID: orig.RoundID, UserID: req.Account, Currency: currency,
				Amount: orig.Amount, TransType: "refund", GameKey: orig.GameKey, Balance: bal.Minor, BalanceNew: cancelled.Minor,
				Status: orders.StatusCancelled, LastIntTransId: orig.IntTransId, WalletLogId: walletLogID(cancelled.OrderID),
			}, req, nil)
			c.dequeue(ctx, req.Account, orig.RoundID)
		}
		return ok(walletData{Balance: finalBalance, Currency: currency})
	})
}

// Cancel takes refunded bets out of the refunded state, so they can be paid out again.
func Cancel(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9JsonReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	var req refundsRequest
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	bal, err := c.balance(ctx, req.Account)
	if err != nil {
		return fail(codePlayerNotFound, "Player not found")
	}
	for _, item := range req.Data {
		orig := c.repeat(ctx, req.Account, item.MTCode)
		if orig == nil || orig.Status != orders.StatusCancelled {
			continue
		}
		orig.Status = orders.StatusOpen
		if err := c.f.Orders().Add(ctx, orig); err != nil {
			logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] update cancelled order in cache failed: %v", req.Account, item.MTCode, err)
		}
	}
	return ok(walletData{Balance: bal.Yuan, Currency: respCurrency(bal.Currency)})
}

// Wins settles several players' bets; each item stands alone, and the answer lists the ones that worked and the ones that did not.
func Wins(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9JsonReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	var req winsRequest
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	result := winsResult{Success: []string{}, Failed: []string{}}
	gk := resolveGameCode(req.GameCode)
	for _, item := range req.Data {
		if cached := c.repeat(ctx, item.Account, item.MTCode); cached != nil {
			result.Success = append(result.Success, item.MTCode)
			continue
		}
		out, locked := c.locked(item.Account, func(ctx context.Context) any {
			last, _ := c.f.Orders().LastByRoundID(ctx, item.Account, item.RoundID)
			var lastIntTransID, betOrderKey string
			if last != nil {
				lastIntTransID, betOrderKey = last.IntTransId, last.OrderID
			}
			bal, err := c.balance(ctx, item.Account)
			if err != nil {
				c.failed(item.Account, item.RoundID, item.MTCode, req, "balance query failed: "+err.Error())
				return false
			}
			orderKey := betOrderKey
			if orderKey == "" {
				orderKey = item.RoundID
			}
			settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vcq9.WalletCode, Username: item.Account, GameKey: gk, OrderKey: orderKey, Currency: vcq9.Currency, Payout: item.Amount})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] wins settle failed: %v", item.Account, item.MTCode, err)
				c.failed(item.Account, item.RoundID, item.MTCode, req, "SettleOrder failed: "+err.Error())
				return false
			}
			c.save(ctx, &orders.Info{
				TransId: item.MTCode, OrderID: item.RoundID, RoundID: item.RoundID, UserID: item.Account,
				Amount: money.ToMinor(item.Amount), TransType: "win", GameKey: gk, Balance: bal.Minor, BalanceNew: settled.Minor,
				Status: orders.StatusSettled, LastIntTransId: lastIntTransID, WalletLogId: walletLogID(settled.OrderID),
			}, req, nil)
			c.dequeue(ctx, item.Account, item.RoundID)
			return true
		})
		if locked && out == true {
			result.Success = append(result.Success, item.MTCode)
		} else {
			result.Failed = append(result.Failed, item.MTCode)
		}
	}
	return ok(result)
}

// applyAdjustment executes one credit or debit adjustment. The caller holds the player's lock.
func (c *call) applyAdjustment(ctx context.Context, item amendItem, gameCode string) error {
	if c.repeat(ctx, item.Account, item.MTCode) != nil {
		return nil
	}
	bal, err := c.balance(ctx, item.Account)
	if err != nil {
		return fmt.Errorf("player not found: %w", err)
	}
	gk := resolveGameCode(gameCode)
	if item.Action == "debit" {
		order, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vcq9.WalletCode, Username: item.Account, GameKey: gk, OrderKey: item.RoundID, RoundNo: item.RoundID, Currency: vcq9.Currency, Amount: item.Amount})
		if err != nil {
			return fmt.Errorf("CreateOrder failed: %w", err)
		}
		c.save(ctx, &orders.Info{
			TransId: item.MTCode, OrderID: item.RoundID, RoundID: item.RoundID, UserID: item.Account,
			Amount: money.ToMinor(item.Amount), TransType: "debit", GameKey: gk, Balance: bal.Minor, BalanceNew: order.Minor,
			Status: orders.StatusOpen, WalletLogId: walletLogID(order.OrderID),
		}, item, nil)
		return nil
	}
	// a credit goes through Direct so an anchor order is created before the settle (the wallet refuses a settle with no order); the
	// mtcode keys it, so it cannot collide with an earlier debit that used the round id
	settled, err := c.f.Direct(ctx, walletflow.DirectIn{VenCode: vcq9.WalletCode, Username: item.Account, GameKey: gk, OrderKey: item.MTCode, RoundNo: item.RoundID, Currency: vcq9.Currency, Amount: item.Amount})
	if err != nil {
		return fmt.Errorf("DirectCredit failed: %w", err)
	}
	c.save(ctx, &orders.Info{
		TransId: item.MTCode, OrderID: item.RoundID, RoundID: item.RoundID, UserID: item.Account,
		Amount: money.ToMinor(item.Amount), TransType: "credit", GameKey: gk, Balance: bal.Minor, BalanceNew: settled.Minor,
		Status: orders.StatusSettled, WalletLogId: walletLogID(settled.OrderID),
	}, item, nil)
	return nil
}

// Amends applies adjustments for several players; each item stands alone.
func Amends(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9JsonReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	var req amendsRequest
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	result := winsResult{Success: []string{}, Failed: []string{}}
	for _, item := range req.Data {
		out, locked := c.locked(item.Account, func(ctx context.Context) any {
			if err := c.applyAdjustment(ctx, item, req.GameCode); err != nil {
				logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] amends adjustment failed: %v", item.Account, item.MTCode, err)
				return false
			}
			return true
		})
		if locked && out == true {
			result.Success = append(result.Success, item.MTCode)
		} else {
			result.Failed = append(result.Failed, item.MTCode)
		}
	}
	return ok(result)
}

// Amend applies one player's adjustments in order; the first to fail ends the call (the ones before it stay applied).
func Amend(ctx context.Context, sc *svc.ServiceContext, _ *types.Cq9JsonReq) any {
	c, deny := start(ctx, sc)
	if deny != nil {
		return deny
	}
	var req amendRequest
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		return fail(codeInvalidParam, err.Error())
	}
	return c.lockedOrFail(req.Account, func(ctx context.Context) any {
		for _, item := range req.Data {
			item.Account = req.Account
			if err := c.applyAdjustment(ctx, item, req.GameCode); err != nil {
				logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] amend adjustment failed: %v", item.Account, item.MTCode, err)
				return serviceError
			}
		}
		bal, err := c.balance(ctx, req.Account)
		if err != nil {
			return fail(codePlayerNotFound, "Player not found")
		}
		return ok(walletData{Balance: bal.Yuan, Currency: respCurrency(bal.Currency)})
	})
}

// enqueue queues a round that has a bet and no endround yet, for the sweeper. A failure is logged, never answered.
func (c *call) enqueue(ctx context.Context, account, roundID string) {
	if c.sc.CQ9Queue == nil {
		return
	}
	if err := c.sc.CQ9Queue.Enqueue(ctx, account, roundID); err != nil {
		logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] queueing the round for settlement failed: %v", account, roundID, err)
	}
}

// dequeue takes a round out of the sweeper's queue: it is closed.
func (c *call) dequeue(ctx context.Context, account, roundID string) {
	if c.sc.CQ9Queue == nil {
		return
	}
	if err := c.sc.CQ9Queue.Dequeue(ctx, account, roundID); err != nil {
		logx.WithContext(ctx).Errorf("[cb|cq9|u=%s|k=%s] taking the round out of the settlement queue failed: %v", account, roundID, err)
	}
}
