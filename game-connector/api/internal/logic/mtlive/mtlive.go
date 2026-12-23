// Package mtlive holds the logic behind MT Live's wallet callbacks: Balance, Bet, CancelBet, BetResult, ReBetResult and Gift.
// MT posts a form whose "msg" is the DES-CBC encrypted JSON of the call, and expects the answer as the DES-CBC encrypted JSON
// {code, message, timestamp, data}, sent as plain text. The key and iv are the vendor's secret: a message that does not decrypt
// is refused with 20002.
//
// Codes: 00000 success; 20001 invalid parameter, 20002 decrypt error, 20004 execution failed, 20101 player not found, 20102
// insufficient balance, 20201 bet not found, 20202 duplicate bet, 20203 bet already settled, 20204 bet already cancelled, 20501
// duplicate gift. A bet is an order under bet_sn; its result is recorded as "settle_<bet_sn>", its cancel as "cancel_<bet_sn>",
// a re-settle as "resettle_<bet_sn>".
package mtlive

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vmt "oa.98ent.com/p9/game-connector/pkg/vendors/mtlive"

	"github.com/zeromicro/go-zero/core/logx"
)

// reqs are the decrypted payloads (MT to us).
type balanceReq struct {
	SystemCode string `json:"system_code"`
	WebId      string `json:"web_id"`
	UserId     string `json:"user_id"`
}

type betReq struct {
	SystemCode string  `json:"system_code"`
	WebId      string  `json:"web_id"`
	UserId     string  `json:"user_id"`
	BetSn      string  `json:"bet_sn"`
	GameCode   string  `json:"game_code"`
	GameName   string  `json:"game_name"`
	TableCode  string  `json:"table_code"`
	PlayCode   string  `json:"play_code"`
	PlayName   string  `json:"play_name"`
	Odds       string  `json:"odds"`
	OrderMoney float64 `json:"order_money"` // the amount to deduct
	OrderTime  string  `json:"order_time"`
	SettleDate string  `json:"settle_date"`
	Currency   string  `json:"currency"`
	Ip         string  `json:"ip"`
}

type cancelBetReq struct {
	SystemCode string `json:"system_code"`
	WebId      string `json:"web_id"`
	UserId     string `json:"user_id"`
	BetSn      string `json:"bet_sn"`
}

type betResultReq struct {
	SystemCode    string  `json:"system_code"`
	WebId         string  `json:"web_id"`
	UserId        string  `json:"user_id"`
	BetSn         string  `json:"bet_sn"`
	ValidMoney    float64 `json:"valid_money"`
	WinMoney      float64 `json:"win_money"` // the amount to credit
	Profit        float64 `json:"profit"`
	SettleTime    string  `json:"settle_time"`
	SettleDate    string  `json:"settle_date"`
	Status        int     `json:"status"` // 2 lose, 3 win, 4 draw
	GameResultUrl string  `json:"game_result_url"`
}

type giftReq struct {
	SystemCode string  `json:"system_code"`
	WebId      string  `json:"web_id"`
	UserId     string  `json:"user_id"`
	TipSn      string  `json:"tip_sn"`
	GameCode   string  `json:"game_code"`
	GameName   string  `json:"game_name"`
	TableCode  string  `json:"table_code"`
	Money      float64 `json:"money"` // the amount to deduct
	DealerId   string  `json:"dealer_id"`
	DealerName string  `json:"dealer_name"`
	GiftId     string  `json:"gift_id"`
	GiftName   string  `json:"gift_name"`
	TranTime   string  `json:"tran_time"`
	Currency   string  `json:"currency"`
}

// envelope is the answer that gets encrypted.
type envelope struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Timestamp string `json:"timestamp"`
	Data      any    `json:"data"`
}

type balanceData struct {
	Balance float64 `json:"balance"`
}

type resultData struct {
	BetSn   string  `json:"bet_sn"`
	Balance float64 `json:"balance"`
}

// call is one callback.
type call struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	st  *vmt.State
	cfg vmt.Config
}

// start loads the config and decrypts the message into dst. A non-empty answer ends the call.
func start(ctx context.Context, sc *svc.ServiceContext, msg string, dst any) (*call, string) {
	cfg, err := vendorcfg.Load[vmt.Config](ctx, sc.VendorCfg, vmt.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|mtlive] config unavailable, request refused: %v", err)
		return nil, ""
	}
	c := &call{ctx: ctx, sc: sc, f: sc.Flow, st: sc.MTLive, cfg: cfg}
	if msg == "" {
		return c, c.fail("20002", "Decrypt error")
	}
	plain, err := vmt.Decrypt(cfg.DesKey, cfg.DesIV, msg)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|mtlive] decrypt msg failed: %v", err)
		return c, c.fail("20002", "Decrypt error")
	}
	if err := json.Unmarshal(plain, dst); err != nil {
		logx.WithContext(ctx).Errorf("[cb|mtlive] unmarshal decrypted payload failed: %v raw=%s", err, plain)
		return c, c.fail("20002", "Decrypt error")
	}
	return c, ""
}

func nowTs() string { return strconv.FormatInt(time.Now().Unix(), 10) }

// reply encrypts an answer; a failure to encrypt answers an empty body, as the legacy gateway did.
func (c *call) reply(code, message string, data any) string {
	b, err := json.Marshal(envelope{Code: code, Message: message, Timestamp: nowTs(), Data: data})
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[cb|mtlive] marshal response failed: %v", err)
		return ""
	}
	enc, err := vmt.Encrypt(c.cfg.DesKey, c.cfg.DesIV, b)
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[cb|mtlive] encrypt response failed: %v", err)
		return ""
	}
	return enc
}

func (c *call) fail(code, message string) string { return c.reply(code, message, nil) }

func (c *call) ok(data any) string { return c.reply("00000", "Success", data) }

// roundIDOf is the round key of a wager: MT's game_name, else the bet_sn, so a round is never keyed by "".
func roundIDOf(gameName, betSn string) string {
	if gameName != "" {
		return gameName
	}
	return betSn
}

// refusal is an answer a hook gives instead of moving money.
type refusal struct{ body string }

func (r refusal) Error() string { return "refused" }

// answer turns what the Processor returned into MT's reply.
func (c *call) answer(err error) string {
	var rf refusal
	switch {
	case errors.As(err, &rf):
		return rf.body
	case errors.Is(err, callback.ErrNoPlayer):
		return c.fail("20101", "Player account not found")
	case errors.Is(err, callback.ErrNoBet):
		return c.fail("20201", "Bet serial number not found")
	case errors.Is(err, callback.ErrLock):
		return c.fail("20004", "Lock failed")
	}
	return c.fail("20004", "Execution failed")
}

func (c *call) seen(ctx context.Context, user, transID string) *orders.Info {
	o, _ := c.f.Orders().ByTransID(ctx, user, transID)
	return o
}

// event is the part of a money operation every MT call shares. round is the failure row's round.
func (c *call) event(user, key, orderKey, round string, amount float64, req any) callback.Event {
	return callback.Event{Vendor: vmt.Code, Account: user, Key: key, OrderKey: orderKey, RoundID: round, Amount: money.ToMinor(amount), Request: req, FailRow: true}
}

// enough refuses a stake the balance cannot cover.
func (c *call) enough(need float64) func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
	return func(_ context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if bal.Yuan < need {
			return callback.Fill{}, refusal{c.reply("20102", "Insufficient balance", balanceData{Balance: bal.Yuan})}
		}
		return callback.Fill{}, nil
	}
}

// Balance answers the player's balance.
func Balance(ctx context.Context, sc *svc.ServiceContext, msg string) string {
	var req balanceReq
	c, deny := start(ctx, sc, msg, &req)
	if c == nil || deny != "" {
		return deny
	}
	if req.UserId == "" {
		return c.fail("20001", "Invalid parameter")
	}
	bal, err := c.f.BalanceOf(ctx, vmt.Code, req.UserId, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|mtlive|u=%s] balance failed: %v", req.UserId, err)
		return c.fail("20101", "Player account not found")
	}
	return c.ok(balanceData{Balance: bal.Yuan})
}

// Bet takes the stake.
func Bet(ctx context.Context, sc *svc.ServiceContext, msg string) string {
	var req betReq
	c, deny := start(ctx, sc, msg, &req)
	if c == nil || deny != "" {
		return deny
	}
	if req.UserId == "" || req.BetSn == "" {
		return c.fail("20001", "Invalid parameter")
	}
	user, transID := req.UserId, req.BetSn
	roundID := roundIDOf(req.GameName, req.BetSn)
	e := c.event(user, transID, transID, req.BetSn, req.OrderMoney, req)
	e.RoundNo, e.GameKey, e.Currency = roundID, req.TableCode, req.Currency
	e.FastDuplicate, e.DupBalance, e.ReadBalance = true, callback.Live, true
	e.BeforeMoney = c.enough(req.OrderMoney)
	e.Audit = func(row *orders.Info, _ callback.Result) { row.RoundID = roundID }
	// The leg is recorded so the round is known to be complete only once every bet of it has settled too: a timer alone cannot
	// tell a round that is still filling from one that is done.
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		c.st.RecordLeg(ctx, user, roundID, transID, &vmt.Leg{Bet: req.OrderMoney, Game: req.TableCode, Play: req.PlayCode})
	}
	res, err := sc.Callback.Bet(ctx, e)
	switch {
	case err != nil:
		return c.answer(err)
	case res.Duplicate:
		return c.reply("20202", "Duplicate bet serial number", balanceData{Balance: res.After.Yuan})
	}
	return c.ok(balanceData{Balance: res.After.Yuan})
}

// CancelBet reverses a bet; a bet already settled has its win taken back first.
func CancelBet(ctx context.Context, sc *svc.ServiceContext, msg string) string {
	var req cancelBetReq
	c, deny := start(ctx, sc, msg, &req)
	if c == nil || deny != "" {
		return deny
	}
	user, transID := req.UserId, req.BetSn
	cancelID := "cancel_" + transID
	e := c.event(user, cancelID, transID, transID, 0, req)
	e.FailKey, e.UndoFailKey, e.Category, e.FastDuplicate = transID, cancelID, 8, true
	e.Find = func(ctx context.Context) *orders.Info { return c.seen(ctx, user, transID) }
	e.BeforeMoney = func(ctx context.Context, e callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		orig := e.Bet
		if orig.Status == orders.StatusCancelled {
			return callback.Fill{}, refusal{c.reply("20204", "Bet already cancelled", balanceData{Balance: money.ToYuan(orig.BalanceNew)})}
		}
		stake := orig.Amount
		fill := callback.Fill{Amount: &stake, Currency: orig.Currency}
		// a bet settled already: its win is rolled back before the stake is cancelled, or the win stays credited
		if settle := c.seen(ctx, user, "settle_"+transID); settle != nil && settle.Amount != 0 {
			win := settle.Amount
			fill.Undo, fill.UndoStrict = &win, true
		}
		return fill, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) { row.RoundID, row.Balance = res.Bet.RoundID, 0 }
	e.AfterMoney = func(ctx context.Context, _ callback.Event, res callback.Result) {
		// a cancelled leg never settles, so it is marked settled and void: it does not hold the round at "still filling"
		c.st.RecordLeg(ctx, user, res.Bet.RoundID, transID, &vmt.Leg{Settled: true, Void: true, Valid: 0})
	}
	res, err := sc.Callback.Cancel(ctx, e)
	switch {
	case err != nil:
		return c.answer(err)
	case res.Duplicate:
		return c.ok(balanceData{Balance: money.ToYuan(res.Row.BalanceNew)})
	}
	return c.ok(balanceData{Balance: res.After.Yuan})
}

// BetResult settles a bet with its win.
func BetResult(ctx context.Context, sc *svc.ServiceContext, msg string) string {
	var req betResultReq
	c, deny := start(ctx, sc, msg, &req)
	if c == nil || deny != "" {
		return deny
	}
	user, transID := req.UserId, req.BetSn
	settleID := "settle_" + transID
	// the order key is the ORIGINAL bet's id (the wallet finds the pending order by it); settleID is only our own record key
	e := c.event(user, settleID, transID, transID, req.WinMoney, req)
	e.FastDuplicate = true
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		if c.seen(ctx, user, transID) == nil {
			return refusal{c.fail("20201", "Bet serial number not found")}
		}
		return nil
	}
	e.Find = func(ctx context.Context) *orders.Info { return c.seen(ctx, user, transID) }
	e.BeforeMoney = func(_ context.Context, e callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		return callback.Fill{Currency: e.Bet.Currency}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) { row.RoundID, row.Balance = res.Bet.RoundID, 0 }
	// valid_money is a signed per-leg figure and the round's real turnover is |sum of valid_money|; confirm valid is write-once,
	// so it is not issued per leg here: the leg is recorded and the round's valid bet is worked out once the round stops changing
	e.AfterMoney = func(ctx context.Context, _ callback.Event, res callback.Result) {
		c.st.RecordLeg(ctx, user, res.Bet.RoundID, transID, &vmt.Leg{Bet: money.ToYuan(res.Bet.Amount), Game: res.Bet.GameKey, Settled: true, Valid: req.ValidMoney})
	}
	res, err := sc.Callback.Settle(ctx, e)
	switch {
	case err != nil:
		return c.answer(err)
	case res.Duplicate:
		return c.reply("20203", "Bet already settled", resultData{BetSn: transID, Balance: money.ToYuan(res.Row.BalanceNew)})
	}
	return c.ok(resultData{BetSn: transID, Balance: res.After.Yuan})
}

// ReBetResult re-settles a bet: the earlier win is rolled back, then the order is settled with the new win.
func ReBetResult(ctx context.Context, sc *svc.ServiceContext, msg string) string {
	var req betResultReq
	c, deny := start(ctx, sc, msg, &req)
	if c == nil || deny != "" {
		return deny
	}
	user, transID := req.UserId, req.BetSn
	resettleID, settleID := "resettle_"+transID, "settle_"+transID
	e := c.event(user, resettleID, transID, transID, req.WinMoney, req)
	e.FastDuplicate, e.Category = true, 8
	var orig *orders.Info
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		orig = c.seen(ctx, user, transID)
		var fill callback.Fill
		if orig != nil {
			fill.GameKey, fill.Currency = orig.GameKey, orig.Currency
		}
		// The bet was settled under the order key transID (see BetResult), which leaves the order closed: the wallet refuses to
		// settle it again, even when the earlier win was 0 (a loss). So the rollback runs whenever a settle record exists at all.
		if prev := c.seen(ctx, user, settleID); prev != nil {
			win := prev.Amount
			fill.Undo, fill.UndoStrict = &win, true
		}
		return fill, nil
	}
	roundOf := func() string {
		if orig != nil {
			return roundIDOf("", orig.RoundID)
		}
		return transID
	}
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.RoundID, row.TransType, row.Balance = roundOf(), "resettle", 0
	}
	// the rollback opened an amend cycle, so the valid bet may be worked out again for this leg with the corrected valid_money
	e.AfterMoney = func(ctx context.Context, e callback.Event, _ callback.Result) {
		bet := 0.0
		if orig != nil {
			bet = money.ToYuan(orig.Amount)
		}
		c.st.RecordLeg(ctx, user, roundOf(), transID, &vmt.Leg{Bet: bet, Game: e.GameKey, Settled: true, Valid: req.ValidMoney})
	}
	res, err := sc.Callback.Settle(ctx, e)
	switch {
	case err != nil:
		return c.answer(err)
	case res.Duplicate:
		return c.ok(resultData{BetSn: transID, Balance: money.ToYuan(res.Row.BalanceNew)})
	}
	return c.ok(resultData{BetSn: transID, Balance: res.After.Yuan})
}

// Gift deducts a gift or tip from the player's balance.
func Gift(ctx context.Context, sc *svc.ServiceContext, msg string) string {
	var req giftReq
	c, deny := start(ctx, sc, msg, &req)
	if c == nil || deny != "" {
		return deny
	}
	user, transID := req.UserId, req.TipSn
	e := c.event(user, transID, transID, req.TipSn, req.Money, req)
	e.RoundNo, e.GameKey, e.Currency = req.TipSn, req.TableCode, req.Currency
	e.FastDuplicate, e.ReadBalance = true, true
	e.BeforeMoney = c.enough(req.Money)
	e.Audit = func(row *orders.Info, _ callback.Result) { row.TransType, row.GameKey = "gift", req.GameCode }
	res, err := sc.Callback.Bet(ctx, e)
	switch {
	case err != nil:
		return c.answer(err)
	case res.Duplicate:
		return c.reply("20501", "Duplicate transaction ID", nil)
	}
	return c.ok(balanceData{Balance: res.After.Yuan})
}
