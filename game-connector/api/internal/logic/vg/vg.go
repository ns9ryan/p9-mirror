// Package vg holds the logic behind VG's seamless-wallet callbacks.
//
// Every call is a signed JSON body; answers are HTTP 200 {"code": n, "balance": x} (balance left out
// when it is 0, as before).
package vg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	vvg "oa.98ent.com/p9/game-connector/pkg/vendors/vg"

	"github.com/zeromicro/go-zero/core/logx"
)

// VG's reply codes.
const (
	codeOK            = 0
	codeSystemError   = 1001
	codeBadParams     = 5001
	codeInsufficient  = 5003
	codePlayerMissing = 5009
	codeSessionFail   = 5013
	codeInvalidAmount = 5016
)

type resp struct {
	Code    int     `json:"code"`
	Balance float64 `json:"balance,omitempty"`
}

func reply(code int, bal float64) resp { return resp{Code: code, Balance: money.FloorBal(bal, 2)} }
func ok(bal float64) resp              { return reply(codeOK, bal) }

// BadBody is what VG gets for a body that is not JSON.
var BadBody = resp{Code: codeBadParams}

// flexFloat reads a JSON number or a numeric string.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

// call is the decoded callback. Not every route uses every field.
type call struct {
	Agent     string          `json:"agent"`
	LoginName string          `json:"loginname"`
	Token     string          `json:"token"`
	RoundID   string          `json:"roundid"`
	TransID   string          `json:"transid"`
	Amount    flexFloat       `json:"amount"`
	Detail    json.RawMessage `json:"detail"`
}

// open checks the configuration, the agent and the signature, and decodes the body.
func open(ctx context.Context, sc *svc.ServiceContext) (*call, vvg.Config, *resp) {
	bad := func(code int) (*call, vvg.Config, *resp) { r := reply(code, 0); return nil, vvg.Config{}, &r }
	cfg, err := vendorcfg.Load[vvg.Config](ctx, sc.VendorCfg, vvg.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|vg] config unavailable: %v", err)
		return bad(codeSystemError)
	}
	body := vendorhttp.Body(ctx)
	if len(body) == 0 {
		return bad(codeBadParams)
	}
	params, sign, err := vvg.ParamsFromJSON(body)
	if err != nil {
		return bad(codeBadParams)
	}
	if a := params["agent"]; a != "" && a != cfg.Agent {
		return bad(codeBadParams)
	}
	if !vvg.VerifySign(params, cfg.APIKey, sign) {
		logx.WithContext(ctx).Errorf("[cb|vg|u=%s] invalid signature", params["loginname"])
		return bad(codeSessionFail)
	}
	var c call
	if err := json.Unmarshal(body, &c); err != nil {
		return bad(codeBadParams)
	}
	return &c, cfg, nil
}

// session checks that the token belongs to this account and keeps it alive.
func session(ctx context.Context, sc *svc.ServiceContext, cfg vvg.Config, token, account string) (*vvg.Session, bool) {
	if token == "" {
		return nil, false
	}
	s, err := sc.VGSessions.Find(ctx, token)
	if err != nil || s == nil {
		return nil, false
	}
	owner := s.UserID
	if owner == "" {
		owner = vvg.StripSuffix(s.LoginName, cfg.Suffix)
	}
	if owner != account {
		return nil, false
	}
	sc.VGSessions.Touch(ctx, token, s, cfg.TokenTTL())
	return s, true
}

// gameOf is the game a call belongs to: the one the session was launched for, else the configured
// default, else the table named in the call's detail.
func gameOf(s *vvg.Session, cfg vvg.Config, detail json.RawMessage) string {
	if s != nil && s.GameID != "" {
		return s.GameID
	}
	if cfg.DefaultGameID != "" {
		return cfg.DefaultGameID
	}
	var m struct {
		TableID  string `json:"tableid"`
		TableIdx string `json:"tableidx"`
	}
	if len(detail) > 0 && json.Unmarshal(detail, &m) == nil {
		if m.TableIdx != "" {
			return m.TableIdx
		}
		return m.TableID
	}
	return ""
}

// recordedGame is the game stored on an earlier order, if any.
func recordedGame(o *orders.Info) string {
	if o == nil {
		return ""
	}
	if o.GameID != "" {
		return o.GameID
	}
	return o.GameKey
}

func balanceOf(ctx context.Context, sc *svc.ServiceContext, account, ccy string) (*walletflow.Balance, error) {
	return sc.Flow.BalanceOf(ctx, vvg.Code, account, ccy)
}

func balNew(o *orders.Info) float64 { return money.ToYuan(o.BalanceNew) }

func Balance(ctx context.Context, sc *svc.ServiceContext, _ *types.VgReq) any {
	c, cfg, bad := open(ctx, sc)
	if bad != nil {
		return *bad
	}
	if c.LoginName == "" {
		return reply(codeBadParams, 0)
	}
	account := vvg.StripSuffix(c.LoginName, cfg.Suffix)
	s, valid := session(ctx, sc, cfg, c.Token, account)
	if !valid {
		return reply(codeSessionFail, 0)
	}
	bal, err := balanceOf(ctx, sc, account, s.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|vg|u=%s] balance failed: %v", account, err)
		return reply(codePlayerMissing, 0)
	}
	return ok(bal.Yuan)
}

// Call is a verified callback, with what the steps share.
type Call struct {
	*call
	cfg      vvg.Config
	account  string
	before   *walletflow.Balance // a bet's balance, read before the lock
	liveBal  *float64            // a failed resettle answers with the balance right now
	resettle bool                // a repeated resettle answers with the live balance
}

// Wallet is VG's side of a money callback (handler/callback.Vendor): the signed body and the replies.
type Wallet struct{}

// failure is a reply VG gets for a bad call; no money has moved.
type failure struct{ code int }

func (f failure) Error() string { return "vg: reply code " + strconv.Itoa(f.code) }

var errSystem = errors.New("vg: system error")

func (Wallet) Open(ctx context.Context, sc *svc.ServiceContext, _ *types.VgReq) (*Call, error) {
	c, cfg, bad := open(ctx, sc)
	if bad != nil {
		return nil, failure{bad.Code}
	}
	return &Call{call: c, cfg: cfg, account: vvg.StripSuffix(c.LoginName, cfg.Suffix)}, nil
}

func (Wallet) Reply(_ context.Context, d *Call, res callback.Result, err error) any {
	bal := res.Before.Yuan
	if d != nil && d.before != nil {
		bal = d.before.Yuan
	}
	if d != nil && d.liveBal != nil {
		bal = *d.liveBal
	}
	var f failure
	switch {
	case errors.As(err, &f):
		return reply(f.code, bal)
	case errors.Is(err, callback.ErrNoPlayer):
		return reply(codePlayerMissing, 0)
	case errors.Is(err, callback.ErrLock):
		return reply(codeSystemError, 0)
	case errors.Is(err, callback.ErrInsufficient):
		return reply(codeInsufficient, bal)
	case err != nil:
		return reply(codeSystemError, bal)
	case res.Duplicate && d.resettle && res.After != (walletflow.Balance{}):
		return ok(res.After.Yuan)
	case res.Duplicate:
		return ok(balNew(res.Row))
	}
	return res.Body
}

// event is what every VG money call has in common.
func (d *Call) event(key, orderKey, game string, yuan float64) callback.Event {
	round := d.RoundID
	if round == "" {
		round = d.TransID
	}
	return callback.Event{
		Vendor: vvg.Code, Account: d.account, Key: key, OrderKey: orderKey, RoundID: round, RoundNo: round, GameKey: game,
		Amount: money.ToMinor(yuan), Request: d.call, FastDuplicate: true,
		Response: func(res callback.Result) any { return ok(res.After.Yuan) },
	}
}

// rowOf gives the audit row VG's shape: the game in both fields, no currency, balances floored to cents.
func rowOf(game string, before func(callback.Result) float64) func(*orders.Info, callback.Result) {
	return func(row *orders.Info, res callback.Result) {
		row.GameID, row.GameKey, row.Currency = game, game, ""
		row.Balance = money.ToMinor(money.FloorBal(before(res), 2))
		row.BalanceNew = money.ToMinor(money.FloorBal(res.After.Yuan, 2))
	}
}

func beforeLock(res callback.Result) float64 { return res.Before.Yuan }
func noBefore(callback.Result) float64       { return 0 }

// plain: VG's "insufficient" is for bets only.
func plain(res callback.Result, err error) (callback.Result, error) {
	if errors.Is(err, callback.ErrInsufficient) {
		err = errSystem
	}
	return res, err
}

// Bet debits a bet.
func Bet(ctx context.Context, sc *svc.ServiceContext, d *Call) (callback.Result, error) {
	c := d.call
	amount := float64(c.Amount)
	if c.LoginName == "" || c.TransID == "" || amount <= 0 {
		return callback.Result{}, failure{codeBadParams}
	}
	s, valid := session(ctx, sc, d.cfg, c.Token, d.account)
	if !valid {
		return callback.Result{}, failure{codeSessionFail}
	}
	game := gameOf(s, d.cfg, c.Detail)
	if game == "" {
		return callback.Result{}, failure{codeBadParams}
	}
	ccy := s.Currency
	if ccy == "" {
		var m struct {
			Currency string `json:"currency"`
		}
		if len(c.Detail) > 0 && json.Unmarshal(c.Detail, &m) == nil {
			ccy = m.Currency
		}
	}
	e := d.event(c.TransID, c.TransID, game, amount)
	e.Currency = ccy
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error { // VG's funds check is outside the lock
		b, err := balanceOf(ctx, sc, d.account, ccy)
		if err != nil {
			return callback.ErrNoPlayer
		}
		d.before = b
		if b.Yuan < amount {
			return failure{codeInsufficient}
		}
		return nil
	}
	e.Audit = rowOf(game, func(callback.Result) float64 { return d.before.Yuan })
	res, err := sc.Callback.Bet(ctx, e)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "insufficient") { // VG matched the wallet's text too
		err = fmt.Errorf("%w: %w", callback.ErrInsufficient, err)
	}
	return res, err
}

// Win credits a win.
func Win(ctx context.Context, sc *svc.ServiceContext, d *Call) (callback.Result, error) {
	c := d.call
	if c.LoginName == "" || c.TransID == "" {
		return callback.Result{}, failure{codeBadParams}
	}
	payout := float64(c.Amount)
	if payout < 0 {
		return callback.Result{}, failure{codeInvalidAmount}
	}
	bet, _ := sc.Flow.Orders().ByTransID(ctx, d.account, c.TransID)
	game := recordedGame(bet)
	if game == "" {
		game = gameOf(nil, d.cfg, c.Detail)
	}
	if game == "" {
		return callback.Result{}, failure{codeBadParams}
	}
	e := d.event("win_"+c.TransID, c.TransID, game, payout)
	e.ReadBalance, e.BalanceOptional = true, true
	e.Audit = rowOf(game, beforeLock)
	// /win carries no valid turnover: queue the bet for the sweeper, which reads it from VG's /vg/bet/users.
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if err := sc.VGQueue.Enqueue(ctx, d.account, c.TransID); err != nil {
			logx.WithContext(ctx).Errorf("[cb|vg|u=%s|k=%s] queueing for the valid-turnover sweeper failed: %v", d.account, c.TransID, err)
		}
	}
	return plain(sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		if bet == nil && payout == 0 { // nothing seen and nothing to pay: acknowledge with the current balance
			return acknowledge(ctx, sc, d, e, game)
		}
		return tx.Settle(ctx, e)
	}))
}

func acknowledge(ctx context.Context, sc *svc.ServiceContext, d *Call, e callback.Event, game string) (callback.Result, error) {
	cur := 0.0
	if b, err := balanceOf(ctx, sc, d.account, ""); err == nil {
		cur = money.FloorBal(b.Yuan, 2)
	}
	sc.Flow.Orders().Save(ctx, &orders.Info{
		TransId: e.Key, OrderID: e.OrderKey, UserID: d.account, RoundID: e.RoundID, GameID: game, GameKey: game,
		TransType: "settle", Balance: money.ToMinor(cur), BalanceNew: money.ToMinor(cur),
		IntTransId: sc.ID.String(), Status: orders.StatusSettled, CreateTime: time.Now(),
	}, d.call, ok(cur), "")
	return callback.Result{Body: ok(cur)}, nil
}

// Cancel cancels an open bet, or voids a bet that was already settled (resettled to 0).
func Cancel(ctx context.Context, sc *svc.ServiceContext, d *Call) (callback.Result, error) {
	c := d.call
	if c.LoginName == "" || c.TransID == "" {
		return callback.Result{}, failure{codeBadParams}
	}
	e := d.event("cancel_"+c.TransID, c.TransID, "", 0)
	e.ReadBalance, e.BalanceOptional = true, true
	return plain(sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		bet, _ := sc.Flow.Orders().ByTransID(ctx, d.account, c.TransID)
		settled, _ := sc.Flow.Orders().ByTransID(ctx, d.account, "win_"+c.TransID)
		game := recordedGame(bet)
		if game == "" && settled != nil {
			game = settled.GameID
		}
		if game == "" {
			game = gameOf(nil, d.cfg, c.Detail)
		}
		if game == "" {
			return callback.Result{}, failure{codeBadParams}
		}
		e.GameKey = game
		row := rowOf(game, beforeLock)
		e.Audit = func(r *orders.Info, res callback.Result) { // a void is booked as a cancel too
			row(r, res)
			r.TransType, r.Amount, r.Status = "cancel", money.ToMinor(float64(c.Amount)), 4
		}
		if settled != nil { // already paid out: take the payout back and settle the bet at 0
			return d.reSettle(ctx, sc, tx, e, 0)
		}
		refund := float64(c.Amount)
		if bet != nil && refund <= 0 {
			refund = money.ToYuan(bet.Amount)
		}
		e.Amount = money.ToMinor(refund)
		return tx.Cancel(ctx, e)
	}))
}

// Resettle sets a bet's final payout again (an absolute amount, stake included).
func Resettle(ctx context.Context, sc *svc.ServiceContext, d *Call) (callback.Result, error) {
	c := d.call
	if c.LoginName == "" || c.TransID == "" {
		return callback.Result{}, failure{codeBadParams}
	}
	payout := float64(c.Amount)
	if payout < 0 {
		return callback.Result{}, failure{codeInvalidAmount}
	}
	bet, _ := sc.Flow.Orders().ByTransID(ctx, d.account, c.TransID)
	game := recordedGame(bet)
	if game == "" {
		if w, _ := sc.Flow.Orders().ByTransID(ctx, d.account, "win_"+c.TransID); w != nil {
			game = w.GameID
		}
	}
	if game == "" {
		game = gameOf(nil, d.cfg, c.Detail)
	}
	if game == "" {
		return callback.Result{}, failure{codeBadParams}
	}
	d.resettle = true
	e := d.event("resettle_"+c.TransID, c.TransID, game, payout)
	e.DupBalance, e.BalanceOptional = callback.Live, true // a repeat answers with the live balance
	audit := rowOf(game, noBefore)
	e.Audit = func(r *orders.Info, res callback.Result) { audit(r, res); r.TransType = "resettle" }
	res, err := sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		return d.reSettle(ctx, sc, tx, e, payout)
	})
	if err != nil && !errors.Is(err, callback.ErrLock) && !errors.Is(err, callback.ErrNoPlayer) {
		cur := 0.0
		if b, berr := balanceOf(ctx, sc, d.account, ""); berr == nil {
			cur = b.Yuan
		}
		d.liveBal = &cur
	}
	return plain(res, err)
}

// paidOut is what the bet has been paid so far: its resettle if it had one, else its win.
func paidOut(ctx context.Context, sc *svc.ServiceContext, account, transID string) (float64, bool) {
	for _, key := range []string{"resettle_" + transID, "win_" + transID} {
		if o, _ := sc.Flow.Orders().ByTransID(ctx, account, key); o != nil {
			return money.ToYuan(o.Amount), true
		}
	}
	return 0, false
}

// reSettle sets the payout of a settled bet to payout (the stake included): the wallet's own resettle adds an amount
// to the payout, so the old payout is rolled back and the bet settled again. The rollback has its own audit row;
// when it is already there (an earlier try failed on the settle) it is not repeated.
func (d *Call) reSettle(ctx context.Context, sc *svc.ServiceContext, tx *callback.Tx, e callback.Event, payout float64) (callback.Result, error) {
	paid, found := paidOut(ctx, sc, d.account, d.TransID)
	if !found {
		logx.WithContext(ctx).Errorf("[cb|vg|u=%s|k=%s] nothing paid out on record, cannot re-settle", d.account, d.TransID)
		return callback.Result{}, errSystem
	}
	var before walletflow.Balance
	if o, _ := sc.Flow.Orders().ByTransID(ctx, d.account, "rollback_"+e.Key); o == nil {
		rb := e
		rb.Key, rb.Amount, rb.Category = "rollback_"+e.Key, money.ToMinor(paid), 8
		rb.ReadBalance, rb.Valid, rb.Audit, rb.Response, rb.AfterMoney = true, nil, nil, nil, nil
		r, err := tx.Rollback(ctx, rb)
		if err != nil {
			return r, err
		}
		before = r.Before
	}
	e.Amount, e.ReadBalance = money.ToMinor(payout), false
	audit := e.Audit
	e.Audit = func(row *orders.Info, res callback.Result) { res.Before = before; audit(row, res) }
	res, err := tx.Settle(ctx, e)
	if err != nil {
		res.Before = before
	}
	return res, err
}
