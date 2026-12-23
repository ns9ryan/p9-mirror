// Package pp holds the logic behind Pragmatic Play's wallet callbacks.
//
// PP posts form-encoded calls signed with a hash. Every answer is HTTP 200 {"error": n, "description": ...}
// plus the fields of the call. Errors answer only error and description: PP's certification rejects extra
// fields. A repeated call (same reference) gets the original transactionId and the CURRENT balance.
//
// A round is queued at /bet; /result settles it when the player wins, /endRound settles it as a loss, /refund
// cancels it, and the sweeper closes rounds PP never called back about.
package pp

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vpp "oa.98ent.com/p9/game-connector/pkg/vendors/pp"

	"github.com/zeromicro/go-zero/core/logx"
)

// PP's error codes.
const (
	errOK                  = 0
	errInsufficientBalance = 1
	errPlayerNotFound      = 2
	errAuthFailed          = 4
	errInvalidHash         = 5
	errBadParams           = 7
	errInternalRetry       = 100 // PP retries
	errEndRoundRetry       = 130
)

// Keys of the records that make each kind of call idempotent.
const (
	resultKey   = "pp_result_"
	bonusKey    = "pp_bonus_"
	jackpotKey  = "pp_jackpot_"
	promoKey    = "pp_promo_"
	adjKey      = "pp_adj_"
	refundKey   = "pp_refund_"
	endRoundKey = "pp_endround_"
)

type commonResp struct {
	Error       int    `json:"error"`
	Description string `json:"description"`
}

type authenticateResp struct {
	UserID      string  `json:"userId"`
	Currency    string  `json:"currency"`
	Cash        float64 `json:"cash"`
	Bonus       float64 `json:"bonus"`
	Token       string  `json:"token,omitempty"`
	Error       int     `json:"error"`
	Description string  `json:"description"`
}

type balanceResp struct {
	Currency    string  `json:"currency"`
	Cash        float64 `json:"cash"`
	Bonus       float64 `json:"bonus"`
	Error       int     `json:"error"`
	Description string  `json:"description"`
}

type betResp struct {
	TransactionID string  `json:"transactionId"`
	Currency      string  `json:"currency"`
	Cash          float64 `json:"cash"`
	Bonus         float64 `json:"bonus"`
	UsedPromo     float64 `json:"usedPromo"`
	Error         int     `json:"error"`
	Description   string  `json:"description"`
}

// winResp is the answer of result, bonusWin, jackpotWin, promoWin and adjustment (no usedPromo).
type winResp struct {
	TransactionID string  `json:"transactionId"`
	Currency      string  `json:"currency"`
	Cash          float64 `json:"cash"`
	Bonus         float64 `json:"bonus"`
	Error         int     `json:"error"`
	Description   string  `json:"description"`
}

type endRoundResp struct {
	Cash        float64 `json:"cash"`
	Bonus       float64 `json:"bonus"`
	Error       int     `json:"error"`
	Description string  `json:"description"`
}

type refundResp struct {
	TransactionID string `json:"transactionId"`
	Error         int    `json:"error"`
	Description   string `json:"description"`
}

func fail(code int, desc string) commonResp { return commonResp{Error: code, Description: desc} }

// BadBody is what a body that cannot be read gets.
var BadBody = fail(errBadParams, "bad request")

func roundCash(v float64) float64 { return money.FloorBal(v, 2) }

// call is one verified callback.
type call struct {
	sc     *svc.ServiceContext
	f      *walletflow.Flow
	p      map[string]string
	cfg    vpp.Config
	userID string
}

// verify reads the form from the raw body and checks the hash and, if both sides have one, the providerId.
func verify(ctx context.Context, sc *svc.ServiceContext) (*call, *commonResp) {
	cfg, err := vpp.LoadConfig(ctx, sc.VendorCfg)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|pp] config unavailable, request refused: %v", err)
		r := fail(errInvalidHash, "Invalid hash code")
		return nil, &r
	}
	form, err := url.ParseQuery(string(vendorhttp.Body(ctx)))
	if err != nil {
		r := fail(errBadParams, "bad request")
		return nil, &r
	}
	p := make(map[string]string, len(form))
	for k, v := range form {
		if len(v) > 0 {
			p[k] = v[0]
		}
	}
	if !vpp.HashOK(p, cfg.SecretKey, p["hash"]) {
		r := fail(errInvalidHash, "Invalid hash code")
		return nil, &r
	}
	if cfg.ProviderID != "" && p["providerId"] != "" && p["providerId"] != cfg.ProviderID {
		r := fail(errBadParams, "invalid providerId")
		return nil, &r
	}
	return &call{sc: sc, f: sc.Flow, p: p, cfg: cfg, userID: p["userId"]}, nil
}

func amountOf(s string) (float64, error) {
	if s == "" {
		return 0, strconv.ErrSyntax
	}
	return strconv.ParseFloat(s, 64)
}

// locked runs fn under the player's wallet lock; a lock failure answers lockCode.
func (c *call) locked(ctx context.Context, lockCode int, fn func(ctx context.Context) any) any {
	var out any
	if err := c.f.WithUser(ctx, walletflow.ParseUsername(c.userID), func(ctx context.Context) error { out = fn(ctx); return nil }); err != nil {
		logx.WithContext(ctx).Errorf("[cb|pp|u=%s] lock failed: %v", c.userID, err)
		return fail(lockCode, "Internal server error")
	}
	return out
}

// refusal is an answer decided before any money moves.
type refusal struct{ r commonResp }

func (r refusal) Error() string { return r.r.Description }

// event is what every money call shares: the vendor, the player, and the request kept with the audit row.
func (c *call) event(key, orderKey, roundID, gameID, currency string, amount int64) callback.Event {
	return callback.Event{Vendor: vpp.Code, Account: c.userID, Key: key, OrderKey: orderKey, RoundID: roundID, RoundNo: roundID, GameKey: gameID,
		Currency: currency, Amount: amount, Request: c.p, FastDuplicate: key != ""}
}

// answer turns what the Processor returned into the reply: a finished call's own body, a refusal as it was decided,
// else the lock or a failed wallet call as lockCode, and an unknown player as playerCode with playerMsg.
func (c *call) answer(res callback.Result, err error, lockCode, playerCode int, playerMsg string) any {
	var rf refusal
	switch {
	case err == nil:
		return res.Body
	case errors.As(err, &rf):
		return rf.r
	case errors.Is(err, callback.ErrLock):
		return fail(lockCode, "Internal server error")
	case errors.Is(err, callback.ErrNoPlayer):
		return fail(playerCode, playerMsg)
	}
	return fail(errInternalRetry, "Internal server error")
}

func (c *call) tag(ref string) string { return "[cb|pp|u=" + c.userID + "|k=" + ref + "]" }

func (c *call) byTrans(ctx context.Context, key string) *orders.Info {
	o, _ := c.f.Orders().ByTransID(ctx, c.userID, key)
	return o
}

func (c *call) balance(ctx context.Context, currency string) (*walletflow.Balance, *commonResp) {
	b, err := c.f.BalanceOf(ctx, vpp.Code, c.userID, currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|pp|u=%s] balance failed: %v", c.userID, err)
		r := fail(errPlayerNotFound, "Player not found or is logged out")
		return nil, &r
	}
	return b, nil
}

// liveCash is the player's balance now: on a repeat the cash cached with the first answer may be stale because
// later callbacks (a result after a jackpot, say) moved the wallet.
func (c *call) liveCash(ctx context.Context, o *orders.Info) (float64, string) {
	fallback := roundCash(money.ToYuan(o.BalanceNew))
	b, _ := c.balance(ctx, o.Currency)
	if b == nil {
		return fallback, o.Currency
	}
	ccy := b.Currency
	if ccy == "" {
		ccy = o.Currency
	}
	return roundCash(b.Yuan), ccy
}

func (c *call) repeatBet(ctx context.Context, o *orders.Info) betResp {
	cash, ccy := c.liveCash(ctx, o)
	return betResp{TransactionID: o.WalletLogId, Currency: ccy, Cash: cash, Error: errOK, Description: "Success"}
}

func (c *call) repeatWin(ctx context.Context, o *orders.Info) winResp {
	cash, ccy := c.liveCash(ctx, o)
	return winResp{TransactionID: o.WalletLogId, Currency: ccy, Cash: cash, Error: errOK, Description: "Success"}
}

// sessionCurrency is the currency the launch token was issued with, and renews the token.
func (c *call) sessionCurrency(ctx context.Context, token, fallback string) string {
	if sess := c.sc.PPSessions.Find(ctx, token); sess != nil && sess.UserID == c.userID {
		c.sc.PPSessions.Touch(ctx, token)
		if sess.Currency != "" {
			return sess.Currency
		}
	}
	return fallback
}

// lastBet is the game key and currency of the player's most recent orders. bonusWin and jackpotWin often leave
// out the gameId, and a credit with no game cannot be booked.
func (c *call) lastBet(ctx context.Context) (game, ccy string) {
	list, _ := c.f.Orders().List(ctx, c.userID)
	for _, o := range list {
		if game == "" {
			switch {
			case o.GameKey != "" && o.GameKey != "0":
				game = o.GameKey
			case o.GameID != "" && o.GameID != "0":
				game = o.GameID
			}
		}
		if ccy == "" {
			ccy = o.Currency
		}
		if game != "" && ccy != "" {
			break
		}
	}
	return game, ccy
}

func (c *call) creditGame(ctx context.Context, gameID string) string {
	if gameID != "" && gameID != "0" {
		return gameID
	}
	if g, _ := c.lastBet(ctx); g != "" {
		return g
	}
	return c.cfg.DefaultGameID
}

func (c *call) creditCurrency(ctx context.Context, token, ccy string) string {
	if ccy != "" {
		return ccy
	}
	if s := c.sessionCurrency(ctx, token, ""); s != "" {
		return s
	}
	if _, l := c.lastBet(ctx); l != "" {
		return l
	}
	return c.f.UserCurrency(ctx, c.userID)
}

// save writes the record that makes a call idempotent.
func (c *call) save(ctx context.Context, o *orders.Info, rsp any) {
	o.UserID = c.userID
	o.CreateTime, o.UpdateTime = time.Now(), time.Now()
	o.IntTransId = c.sc.ID.String()
	c.f.Orders().Save(ctx, o, c.p, rsp, "")
}

func minor(v float64) int64 { return money.ToMinor(v) }

// ---- authenticate / balance -----------------------------------------------------------------------

func Authenticate(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	c, bad := verify(ctx, sc)
	if bad != nil {
		return *bad
	}
	token := c.p["token"]
	if token == "" {
		return fail(errBadParams, "token required")
	}
	sess := sc.PPSessions.Find(ctx, token)
	if sess == nil {
		return fail(errAuthFailed, "Player authentication failed due to invalid, not found or expired token")
	}
	sc.PPSessions.Touch(ctx, token)
	c.userID = sess.UserID
	b, bad := c.balance(ctx, sess.Currency)
	if bad != nil {
		return *bad
	}
	return authenticateResp{UserID: sess.UserID, Currency: b.Currency, Cash: roundCash(b.Yuan), Token: token, Error: errOK, Description: "Success"}
}

func Balance(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	c, bad := verify(ctx, sc)
	if bad != nil {
		return *bad
	}
	if c.userID == "" {
		return fail(errBadParams, "userId required")
	}
	b, bad := c.balance(ctx, c.sessionCurrency(ctx, c.p["token"], ""))
	if bad != nil {
		return *bad
	}
	return balanceResp{Currency: b.Currency, Cash: roundCash(b.Yuan), Error: errOK, Description: "Success"}
}

// ---- bet ------------------------------------------------------------------------------------------

func Bet(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	c, bad := verify(ctx, sc)
	if bad != nil {
		return *bad
	}
	gameID, roundID, ref := c.p["gameId"], c.p["roundId"], c.p["reference"]
	if c.userID == "" || gameID == "" || roundID == "" || ref == "" {
		return fail(errBadParams, "missing required fields")
	}
	amount, err := amountOf(c.p["amount"])
	if err != nil || amount < 0 {
		return fail(errBadParams, "invalid amount")
	}
	currency := c.sessionCurrency(ctx, c.p["token"], "")
	at := time.Now()
	if ts, e := strconv.ParseInt(c.p["timestamp"], 10, 64); e == nil {
		at = time.UnixMilli(ts)
	}
	e := c.event(ref, ref, roundID, gameID, currency, minor(amount))
	e.At, e.ReadBalance = at, true
	e.Audit = func(row *orders.Info, res callback.Result) { row.GameID, row.Currency = gameID, res.After.Currency }
	e.BeforeMoney = func(_ context.Context, _ callback.Event, before walletflow.Balance) (callback.Fill, error) {
		if before.Yuan < amount {
			return callback.Fill{}, refusal{fail(errInsufficientBalance, "Insufficient balance")}
		}
		return callback.Fill{Currency: before.Currency}, nil
	}
	e.Response = func(res callback.Result) any {
		return betResp{TransactionID: res.Row.WalletLogId, Currency: res.After.Currency, Cash: roundCash(res.After.Yuan), Error: errOK, Description: "Success"}
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		// Losing rounds get no result call and endRound is optional, so the sweeper watches the round.
		if err := c.sc.PPQueue.Enqueue(ctx, c.userID, roundID); err != nil {
			logx.WithContext(ctx).Errorf("%s queueing for the settle sweeper failed: %v", c.tag(ref), err)
		}
	}
	res, err := c.sc.Callback.Bet(ctx, e)
	if err == nil && res.Duplicate {
		return c.repeatBet(ctx, res.Row)
	}
	return c.answer(res, err, errInternalRetry, errPlayerNotFound, "Player not found or is logged out")
}

// ---- result / jackpotWin / promoWin / bonusWin ----------------------------------------------------

func Result(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	return creditWin(ctx, sc, resultKey, "result")
}

func JackpotWin(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	return creditWin(ctx, sc, jackpotKey, "jackpot")
}

// PromoWin pays tournament, cashback and jackpot-campaign prizes. Unlike bonusWin it MUST credit.
func PromoWin(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	return creditWin(ctx, sc, promoKey, "promo")
}

// BonusWin is an end-of-campaign checksum under PP's recommended free-spin policy: each win is credited on
// /result, so this only acknowledges with the current balance. Crediting it too would pay twice.
func BonusWin(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	c, bad := verify(ctx, sc)
	if bad != nil {
		return *bad
	}
	ref := c.p["reference"]
	if c.userID == "" || ref == "" {
		return fail(errBadParams, "missing required fields")
	}
	amount, err := amountOf(c.p["amount"])
	if err != nil || amount < 0 {
		return fail(errBadParams, "invalid amount")
	}
	currency := c.creditCurrency(ctx, c.p["token"], "")
	key := bonusKey + ref
	if o := c.byTrans(ctx, key); o != nil {
		return c.repeatWin(ctx, o)
	}
	return c.locked(ctx, errInternalRetry, func(ctx context.Context) any {
		if o := c.byTrans(ctx, key); o != nil {
			return c.repeatWin(ctx, o)
		}
		b, bad := c.balance(ctx, currency)
		if bad != nil {
			return *bad
		}
		game := c.creditGame(ctx, c.p["gameId"])
		round := first(c.p["roundId"], ref)
		id := c.sc.ID.String()
		rsp := winResp{TransactionID: id, Currency: b.Currency, Cash: roundCash(b.Yuan), Error: errOK, Description: "Success"}
		logx.WithContext(ctx).Infof("%s bonusWin acknowledged only (bonusCode=%s amount=%.2f cash=%.2f)", c.tag(ref), c.p["bonusCode"], amount, b.Yuan)
		c.save(ctx, &orders.Info{
			TransId: key, OrderID: key, RoundID: round, GameID: game, GameKey: game, Amount: minor(amount), Currency: b.Currency,
			TransType: "bonus_ack", BalanceNew: b.Minor, WalletLogId: id, Status: orders.StatusSettled,
		}, rsp)
		return rsp
	})
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func creditWin(ctx context.Context, sc *svc.ServiceContext, prefix, kind string) any {
	c, bad := verify(ctx, sc)
	if bad != nil {
		return *bad
	}
	ref := c.p["reference"]
	if c.userID == "" || ref == "" {
		return fail(errBadParams, "missing required fields")
	}
	amount, err := amountOf(c.p["amount"])
	if err != nil || amount < 0 {
		return fail(errBadParams, "invalid amount")
	}
	if kind == "promo" && (c.p["campaignId"] == "" || c.p["campaignType"] == "" || c.p["currency"] == "") {
		return fail(errBadParams, "missing required fields")
	}
	gameID, roundID := c.p["gameId"], c.p["roundId"]
	currency := c.creditCurrency(ctx, c.p["token"], c.p["currency"])
	key := prefix + ref
	// Prize Drop: a promoWinAmount on a result is credited together with the amount.
	promoWin := 0.0
	if kind == "result" {
		if v, e := amountOf(c.p["promoWinAmount"]); e == nil && v > 0 {
			promoWin = v
		}
	}
	total := amount + promoWin
	settleOpen := kind == "result" && roundID != ""
	var skipped bool
	e := c.event(key, key, first(roundID, ref), gameID, currency, minor(total))
	e.Open, e.NoBet = settleOpen, callback.NoBetDirect
	e.BeforeMoney = func(ctx context.Context, e callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		lg := logx.WithContext(ctx)
		if promoWin > 0 {
			lg.Infof("%s result Prize Drop promoWin=%.2f campaign=%s", c.tag(ref), promoWin, c.p["promoCampaignID"])
		}
		// A result settles the open bet of its round.
		if bet := e.Bet; bet != nil {
			stake := bet.Amount
			return callback.Fill{GameKey: first(bet.GameKey, bet.GameID, gameID), Currency: bet.Currency, SettleValid: &stake}, nil
		}
		game := c.creditGame(ctx, gameID)
		if game == "" {
			lg.Errorf("%s %s has no gameId and no recent bet or default_game_id", c.tag(ref), kind)
			return callback.Fill{}, refusal{fail(errBadParams, "gameId required")}
		}
		// amount 0 is a loss: acknowledge with the current balance (a Prize Drop prize still needs crediting).
		skipped = total == 0
		return callback.Fill{GameKey: game, Skip: skipped}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.GameID, row.Currency, row.Balance, row.LastIntTransId = "settle", row.GameKey, res.After.Currency, 0, ""
		if res.Bet != nil {
			row.OrderID = first(res.Bet.OrderID, res.Bet.TransId)
		}
		if skipped {
			row.WalletLogId = c.sc.ID.String()
		}
	}
	e.Response = func(res callback.Result) any {
		return winResp{TransactionID: res.Row.WalletLogId, Currency: res.After.Currency, Cash: roundCash(res.After.Yuan), Error: errOK, Description: "Success"}
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if settleOpen && !skipped {
			if err := c.sc.PPQueue.Dequeue(ctx, c.userID, roundID); err != nil {
				logx.WithContext(ctx).Errorf("%s leaving the settle queue failed: %v", c.tag(ref), err)
			}
		}
	}
	var res callback.Result
	if settleOpen {
		res, err = c.sc.Callback.Settle(ctx, e)
	} else {
		res, err = c.sc.Callback.Direct(ctx, e)
	}
	if err == nil && res.Duplicate {
		return c.repeatWin(ctx, res.Row)
	}
	if total == 0 {
		return c.answer(res, err, errInternalRetry, errInternalRetry, "Player not found or is logged out")
	}
	return c.answer(res, err, errInternalRetry, errInternalRetry, "Internal server error")
}

// ---- adjustment -----------------------------------------------------------------------------------

// Adjustment corrects a live-casino balance; the amount may be negative. Idempotent on reference.
func Adjustment(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	c, bad := verify(ctx, sc)
	if bad != nil {
		return *bad
	}
	gameID, roundID, ref := c.p["gameId"], c.p["roundId"], c.p["reference"]
	if c.userID == "" || gameID == "" || roundID == "" || ref == "" {
		return fail(errBadParams, "missing required fields")
	}
	amount, err := amountOf(c.p["amount"])
	if err != nil {
		return fail(errBadParams, "invalid amount")
	}
	currency := c.creditCurrency(ctx, c.p["token"], c.p["currency"])
	key := adjKey + ref
	var skipped bool
	e := c.event(key, key, roundID, gameID, currency, minor(amount))
	e.ReadBalance = true
	if v, e2 := amountOf(c.p["validBetAmount"]); e2 == nil && v >= 0 {
		valid := minor(v)
		e.Valid = &valid
	}
	e.BeforeMoney = func(_ context.Context, _ callback.Event, before walletflow.Balance) (callback.Fill, error) {
		if amount == 0 { // nothing to move: acknowledge with the current balance
			skipped = true
			return callback.Fill{Skip: true}, nil
		}
		if amount < 0 && before.Yuan < -amount {
			return callback.Fill{}, refusal{fail(errInsufficientBalance, "Insufficient balance")}
		}
		return callback.Fill{Currency: before.Currency}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.GameID, row.Currency, row.Balance = "adjustment", gameID, res.After.Currency, 0
		if skipped {
			row.WalletLogId = c.sc.ID.String()
		}
	}
	e.Response = func(res callback.Result) any {
		return winResp{TransactionID: res.Row.WalletLogId, Currency: res.After.Currency, Cash: roundCash(res.After.Yuan), Error: errOK, Description: "Success"}
	}
	res, err := c.sc.Callback.Direct(ctx, e)
	if err == nil && res.Duplicate {
		return c.repeatWin(ctx, res.Row)
	}
	return c.answer(res, err, errInternalRetry, errPlayerNotFound, "Player not found or is logged out")
}

// ---- endRound -------------------------------------------------------------------------------------

// EndRound closes a round. PP calls /result only for a win, so a round that ends with its bet still open is
// a loss and is settled here with a zero payout. It may arrive more than once.
func EndRound(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	c, bad := verify(ctx, sc)
	if bad != nil {
		return *bad
	}
	roundID, gameID := c.p["roundId"], c.p["gameId"]
	if c.userID == "" || roundID == "" {
		return fail(errBadParams, "missing required fields")
	}
	currency := c.sessionCurrency(ctx, c.p["token"], "")
	dequeue := func(ctx context.Context) {
		if err := c.sc.PPQueue.Dequeue(ctx, c.userID, roundID); err != nil {
			logx.WithContext(ctx).Errorf("%s leaving the settle queue failed: %v", c.tag(roundID), err)
		}
	}
	e := c.event("", "", roundID, gameID, currency, 0)
	e.Open, e.NoBet = true, callback.NoBetAck
	e.BeforeMoney = func(_ context.Context, e callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		stake := e.Bet.Amount
		return callback.Fill{GameKey: first(e.Bet.GameKey, e.Bet.GameID, gameID), Currency: e.Bet.Currency, SettleValid: &stake}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransId, row.OrderID, row.Status = endRoundKey+roundID, first(res.Bet.OrderID, res.Bet.TransId), 4
		row.GameID, row.Currency, row.Balance, row.LastIntTransId = row.GameKey, res.After.Currency, 0, ""
	}
	e.Response = func(res callback.Result) any {
		return endRoundResp{Cash: roundCash(res.After.Yuan), Error: errOK, Description: "Success"}
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) { dequeue(ctx) }
	res, err := c.sc.Callback.Settle(ctx, e)
	if err == nil && res.Body == nil { // no open bet: the round is closed, the balance is all there is to answer
		dequeue(ctx)
		b, bad := c.balance(ctx, currency)
		if bad != nil {
			return fail(errEndRoundRetry, bad.Description)
		}
		return endRoundResp{Cash: roundCash(b.Yuan), Error: errOK, Description: "Success"}
	}
	if err == nil {
		return res.Body
	}
	if errors.Is(err, callback.ErrNoPlayer) {
		dequeue(ctx)
		return fail(errEndRoundRetry, "Player not found or is logged out")
	}
	return fail(errEndRoundRetry, "Internal server error")
}

// ---- refund ---------------------------------------------------------------------------------------

func Refund(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	c, bad := verify(ctx, sc)
	if bad != nil {
		return *bad
	}
	ref := c.p["reference"]
	if c.userID == "" || ref == "" {
		return fail(errBadParams, "missing required fields")
	}
	key := refundKey + ref
	e := c.event(key, ref, "", "", "", 0)
	e.BetKey, e.NoBet = ref, callback.NoBetAck
	e.BeforeMoney = func(_ context.Context, e callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		back := e.Bet.Amount
		if v, e2 := amountOf(c.p["amount"]); e2 == nil && v >= 0 {
			back = minor(v)
		}
		return callback.Fill{GameKey: first(e.Bet.GameKey, e.Bet.GameID, c.p["gameId"]), Currency: e.Bet.Currency, Amount: &back}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.GameID, row.Currency, row.Balance, row.LastIntTransId = "refund", row.GameKey, res.After.Currency, 0, ""
	}
	e.Response = func(res callback.Result) any {
		return refundResp{TransactionID: res.Row.WalletLogId, Error: errOK, Description: "Success"}
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, res callback.Result) {
		if res.Bet.RoundID != "" {
			if err := c.sc.PPQueue.Dequeue(ctx, c.userID, res.Bet.RoundID); err != nil {
				logx.WithContext(ctx).Errorf("%s leaving the settle queue failed: %v", c.tag(ref), err)
			}
		}
	}
	res, err := c.sc.Callback.Cancel(ctx, e)
	switch {
	case err == nil && res.Duplicate:
		return refundResp{TransactionID: res.Row.WalletLogId, Error: errOK, Description: "Success"}
	case err == nil && res.Body != nil:
		return res.Body
	case err == nil, errors.Is(err, callback.ErrNoPlayer): // a bet we never saw: nothing to give back
		return refundResp{TransactionID: c.sc.ID.String(), Error: errOK, Description: "Success"}
	}
	return fail(errInternalRetry, "Internal server error")
}

// SessionExpired forgets a launch token (optional on PP's side).
func SessionExpired(ctx context.Context, sc *svc.ServiceContext, _ *types.PpReq) any {
	c, bad := verify(ctx, sc)
	if bad != nil {
		return *bad
	}
	sc.PPSessions.Delete(ctx, c.p["token"])
	return commonResp{Error: errOK, Description: "Success"}
}
