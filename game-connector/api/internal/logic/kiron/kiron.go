// Package kiron holds the logic behind the QT Platform (Kiron Interactive) common wallet callbacks: verify session, balance,
// withdrawal (DEBIT) and deposit (CREDIT) on POST /transactions, rollback, and rewards. Auth is a shared Pass-Key header; the
// Wallet-Session header (the walletSessionId minted at launch) is enforced only on verify session and withdrawal.
//
// A round holds several withdrawals and deposits. Each withdrawal is its own wallet order (order key = txnId). Deposits settle
// the bet named by betId (else the round's first open bet), cumulatively: a later deposit takes the previous payout back and
// settles again with previous + new. Failures are an HTTP status with {code, message}.
package kiron

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vkiron "oa.98ent.com/p9/game-connector/pkg/vendors/kiron"

	"github.com/zeromicro/go-zero/core/logx"
)

// QT's error codes.
const (
	errAccountBlocked = "ACCOUNT_BLOCKED"
	errInvalidToken   = "INVALID_TOKEN"
	errLoginFailed    = "LOGIN_FAILED"
	errDeclined       = "REQUEST_DECLINED"
	errInsufficient   = "INSUFFICIENT_FUNDS"
	errUnknown        = "UNKNOWN_ERROR"
	statusCreatedTxn  = http.StatusCreated
)

// flexBool is QT's "completed": a JSON bool, or the strings "true" / "false".
type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	*b = flexBool(strings.EqualFold(string(bytes.Trim(data, `"`)), "true"))
	return nil
}

// txnReq is the body of POST /transactions: txnType DEBIT is a withdrawal (a bet), CREDIT a deposit (a payout).
type txnReq struct {
	TxnType        string   `json:"txnType"`
	TxnID          string   `json:"txnId"`
	BetID          string   `json:"betId"` // CREDIT only: the txnId of the related bet (optional)
	PlayerID       string   `json:"playerId"`
	RoundID        string   `json:"roundId"`
	Amount         float64  `json:"amount"`
	Currency       string   `json:"currency"`
	BonusBetAmount float64  `json:"bonusBetAmount"`
	BonusType      string   `json:"bonusType"`
	GameID         string   `json:"gameId"`
	Completed      flexBool `json:"completed"`
}

// rollbackReq is the body of POST /transactions/rollback.
type rollbackReq struct {
	BetID     string   `json:"betId"`
	TxnID     string   `json:"txnId"`
	PlayerID  string   `json:"playerId"`
	RoundID   string   `json:"roundId"`
	Amount    float64  `json:"amount"`
	Currency  string   `json:"currency"`
	GameID    string   `json:"gameId"`
	Completed flexBool `json:"completed"`
}

// rewardReq is the body of POST /bonus/rewards (tournament and campaign prizes).
type rewardReq struct {
	RewardType  string  `json:"rewardType"`
	RewardTitle string  `json:"rewardTitle"`
	TxnID       string  `json:"txnId"`
	PlayerID    string  `json:"playerId"`
	Amount      float64 `json:"amount"`
	Currency    string  `json:"currency"`
}

type errorRsp struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type balanceRsp struct {
	Balance  float64 `json:"balance"`
	Currency string  `json:"currency"`
}

// txnRsp: referenceId is omitted for a rollback of a bet we never booked.
type txnRsp struct {
	Balance     float64 `json:"balance"`
	ReferenceID string  `json:"referenceId,omitempty"`
}

func refuse(status int, code, msg string) vendorhttp.Status {
	return vendorhttp.Status{Code: status, Body: errorRsp{Code: code, Message: msg}}
}

// BadBody is what a body that is not JSON gets.
var BadBody any = refuse(http.StatusBadRequest, errDeclined, "invalid request")

// floorBal floors every balance returned to 2 places (fiat); it never rounds up.
func floorBal(b float64) float64 { return money.FloorBal(b, 2) }

func units(f float64) int64 { return money.ToMinor(f) }
func yuan(u int64) float64  { return money.ToYuan(u) }

// authorize checks the Pass-Key header; it returns the refusal to answer with, or nil.
func authorize(ctx context.Context, sc *svc.ServiceContext) any {
	cfg, err := vendorcfg.Load[vkiron.Config](ctx, sc.VendorCfg, vkiron.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|kiron] config unavailable, request refused: %v", err)
		return refuse(http.StatusUnauthorized, errLoginFailed, "The given pass-key is incorrect.")
	}
	if !cfg.PassKeyOK(vendorhttp.Header(ctx, "Pass-Key")) {
		logx.WithContext(ctx).Infof("[cb|kiron] pass-key check failed")
		return refuse(http.StatusUnauthorized, errLoginFailed, "The given pass-key is incorrect.")
	}
	return nil
}

// session resolves the Wallet-Session header; nil when it is missing, expired or not this player's.
func session(ctx context.Context, sc *svc.ServiceContext, player string) *vkiron.Session {
	sess := sc.Kiron.Session(ctx, vendorhttp.Header(ctx, "Wallet-Session"))
	if sess == nil || sess.PlayerID != player {
		return nil
	}
	return sess
}

// balanceOf reads the player's balance, or returns the refusal to answer with when it cannot be trusted. The balance call
// reports a bad user as a non-success code with no error and a zero balance, so the code is checked: a disabled account or
// game is ACCOUNT_BLOCKED 403 where QT allows it (blocked403: verify session, withdrawal), anything else is failStatus/failCode.
func balanceOf(ctx context.Context, sc *svc.ServiceContext, player, ccy string, blocked403 bool, failStatus int, failCode string) (*walletflow.Balance, any) {
	bal, err := sc.Flow.BalanceOf(ctx, vkiron.Code, player, ccy)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|kiron|u=%s] balance failed: %v", player, err)
		return nil, refuse(failStatus, failCode, "balance query failed")
	}
	if bal.Code == int32(wallet.Code_SUCCESS) {
		return bal, nil
	}
	logx.WithContext(ctx).Infof("[cb|kiron|u=%s] balance code=%d msg=%s", player, bal.Code, bal.Msg)
	if blocked403 && (bal.Code == int32(wallet.Code_ACCOUNT_DISABLED) || bal.Code == int32(wallet.Code_GAME_DISABLED)) {
		return nil, refuse(http.StatusForbidden, errAccountBlocked, "The player account is blocked.")
	}
	return nil, refuse(failStatus, failCode, "balance query failed")
}

// respondBalance answers verify session and balance with the player's current balance.
func respondBalance(ctx context.Context, sc *svc.ServiceContext, player, ccy string, blocked403 bool) any {
	bal, refusal := balanceOf(ctx, sc, player, ccy, blocked403, http.StatusBadRequest, errDeclined)
	if refusal != nil {
		return refusal
	}
	return balanceRsp{Balance: floorBal(bal.Yuan), Currency: bal.Currency}
}

// VerifySession is GET /accounts/:playerId/session.
func VerifySession(ctx context.Context, sc *svc.ServiceContext, req *types.KironAccountReq) any {
	if deny := authorize(ctx, sc); deny != nil {
		return deny
	}
	sess := session(ctx, sc, req.PlayerId)
	if sess == nil {
		return refuse(http.StatusBadRequest, errInvalidToken, "Missing, invalid or expired wallet session token.")
	}
	return respondBalance(ctx, sc, req.PlayerId, sess.Currency, true)
}

// Balance is GET /accounts/:playerId/balance; the session is optional here.
func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.KironAccountReq) any {
	if deny := authorize(ctx, sc); deny != nil {
		return deny
	}
	ccy := ""
	if sess := session(ctx, sc, req.PlayerId); sess != nil {
		ccy = sess.Currency
	}
	return respondBalance(ctx, sc, req.PlayerId, ccy, false)
}

// tx carries one money-moving request through its handler.
type tx struct {
	ctx   context.Context
	sc    *svc.ServiceContext
	f     *walletflow.Flow
	user  string
	id    string // the txnId
	round string
	game  string
	ccy   string
	raw   any // the request, for the audit rows
}

func newTx(ctx context.Context, sc *svc.ServiceContext, user, id, round, game, ccy string, raw any) *tx {
	return &tx{ctx: ctx, sc: sc, f: sc.Flow, user: user, id: id, round: round, game: game, ccy: ccy, raw: raw}
}

func (t *tx) tag() string { return "[cb|kiron|u=" + t.user + "|k=" + t.id + "]" }

func (t *tx) ok(status int, balance float64, ref string) any {
	return vendorhttp.Status{Code: status, Body: txnRsp{Balance: floorBal(balance), ReferenceID: ref}}
}

// failed records a failed wallet call in the audit table only.
func (t *tx) failed(req any, reason string) {
	t.f.Orders().Failed(t.ctx, &orders.Info{UserID: t.user, RoundID: t.round, TransId: t.id, IntTransId: t.sc.ID.String(), CreateTime: time.Now()}, req, reason)
}

// refusal is an answer a step gives instead of moving money.
type refusal struct{ r any }

func (refusal) Error() string { return "refused" }

// answer is the reply of a call the Processor ended: a refusal carries its own, an unknown player or a lock failure and any
// other failure answer as before. msg is the route's own failure text.
func answer(err error, msg string) any {
	var rf refusal
	switch {
	case errors.As(err, &rf):
		return rf.r
	case errors.Is(err, callback.ErrNoPlayer):
		return refuse(http.StatusInternalServerError, errUnknown, "balance query failed")
	case errors.Is(err, callback.ErrLock):
		return refuse(http.StatusInternalServerError, errUnknown, "lock timeout")
	}
	return refuse(http.StatusInternalServerError, errUnknown, msg)
}

// body is what a booked call replies with and stores.
func body(res callback.Result) any {
	return txnRsp{Balance: floorBal(res.After.Yuan), ReferenceID: res.Row.WalletLogId}
}

// shape gives an audit row Kiron's form: the game in both fields, no balance before.
func shape(r *orders.Info, gameKey string) { r.GameID, r.GameKey, r.Balance = gameKey, gameKey, 0 }

// event is the common part of a call: the vendor, the player, this txnId and the request.
func (t *tx) event() callback.Event {
	return callback.Event{Vendor: vkiron.Code, Account: t.user, Key: t.id, RoundID: t.round, Currency: t.ccy, Request: t.raw, FastDuplicate: true}
}

// reply turns the end of a call into its answer: a duplicate gets the stored balance and reference back.
func (t *tx) reply(status int, res callback.Result, err error, msg string) any {
	switch {
	case err != nil:
		return answer(err, msg)
	case res.Duplicate:
		return t.ok(status, yuan(res.Row.BalanceNew), res.Row.WalletLogId)
	}
	return vendorhttp.Status{Code: status, Body: res.Body}
}

// row writes a record that moves no money: bal is the balance now, ref the reference the caller is given.
func (t *tx) row(ctx context.Context, tx *callback.Tx, e callback.Event, bal *walletflow.Balance, transType string, status int, ref string) callback.Result {
	gameKey := e.GameKey
	e.Audit = func(r *orders.Info, _ callback.Result) {
		shape(r, gameKey)
		r.TransType, r.Status, r.BalanceNew, r.WalletLogId = transType, status, units(bal.Yuan), ref
	}
	e.Response = func(callback.Result) any { return txnRsp{Balance: floorBal(bal.Yuan), ReferenceID: ref} }
	return tx.Row(ctx, e)
}

// bookPayout credits a payout that has no bet: a zero-stake order is opened and settled for the amount (and cancelled again
// when the settle fails).
func (t *tx) bookPayout(ctx context.Context, tx *callback.Tx, gameKey string, amount float64, transType string) (callback.Result, error) {
	zero := int64(0)
	e := t.event()
	e.OrderKey, e.RoundNo, e.GameKey, e.Amount, e.Valid = t.id, t.round, gameKey, units(amount), &zero
	e.Find, e.NoBet, e.CancelZeroBet, e.FailRow = func(context.Context) *orders.Info { return nil }, callback.NoBetZeroBet, true, true
	e.Audit = func(r *orders.Info, _ callback.Result) { shape(r, gameKey); r.TransType = transType }
	e.Response = body
	return tx.Settle(ctx, e)
}

func (t *tx) latestOf(bet *orders.Info) *orders.Info {
	if l, _ := t.f.Orders().LastByOrderID(t.ctx, t.user, bet.TransId); l != nil {
		return l
	}
	return bet
}

// findBet picks the bet a deposit belongs to and that bet's latest record: the betId when given, else the round's earliest
// open bet, else its first bet (all settled: settle again). Cancelled bets are skipped.
func (t *tx) findBet(betID string) (bet, latest *orders.Info) {
	try := func(o *orders.Info) bool {
		if o == nil || o.TransType != "bet" {
			return false
		}
		l := t.latestOf(o)
		if l.Status == orders.StatusCancelled {
			return false
		}
		bet, latest = o, l
		return true
	}
	if betID != "" {
		o, _ := t.f.Orders().ByTransID(t.ctx, t.user, betID)
		if try(o) {
			return
		}
	}
	open, _ := t.f.Orders().OpenBets(t.ctx, t.user, t.round)
	for _, o := range open {
		if try(o) {
			return
		}
	}
	first, _ := t.f.Orders().FirstByRoundID(t.ctx, t.user, t.round)
	try(first)
	return
}

func gameKeyOf(o *orders.Info, fallback string) string {
	if o.GameKey != "" {
		return o.GameKey
	}
	return fallback
}

func invalidStatus(err error) bool { return errors.Is(err, wallet.ErrInvalidOrderStatus) }

// decode reads the raw body into dst.
func decode(ctx context.Context, dst any) bool {
	return json.Unmarshal(vendorhttp.Body(ctx), dst) == nil
}

// Transaction is POST /transactions: DEBIT is a withdrawal, CREDIT a deposit.
func Transaction(ctx context.Context, sc *svc.ServiceContext, _ *types.KironBodyReq) any {
	if deny := authorize(ctx, sc); deny != nil {
		return deny
	}
	var req txnReq
	if !decode(ctx, &req) {
		return BadBody
	}
	req.TxnID, req.PlayerID, req.RoundID = strings.TrimSpace(req.TxnID), strings.TrimSpace(req.PlayerID), strings.TrimSpace(req.RoundID)
	if req.TxnID == "" || req.PlayerID == "" || req.RoundID == "" || req.Amount < 0 {
		return BadBody
	}
	t := newTx(ctx, sc, req.PlayerID, req.TxnID, req.RoundID, req.GameID, req.Currency, req)
	logx.WithContext(ctx).Infof("%s %s round=%s bet=%s amount=%v game=%s completed=%v", t.tag(), req.TxnType, req.RoundID, req.BetID, req.Amount, req.GameID, bool(req.Completed))
	switch req.TxnType {
	case "DEBIT":
		if req.GameID == "" {
			return refuse(http.StatusBadRequest, errDeclined, "gameId is required")
		}
		return t.withdraw(&req)
	case "CREDIT":
		return t.deposit(&req)
	default:
		return refuse(http.StatusBadRequest, errDeclined, "unsupported txnType")
	}
}

func (t *tx) withdraw(req *txnReq) any {
	e := t.event()
	e.OrderKey, e.RoundNo, e.GameKey, e.Amount, e.FailRow = t.id, t.round, req.GameID, units(req.Amount), true
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		if session(ctx, t.sc, t.user) == nil {
			return refusal{refuse(http.StatusBadRequest, errInvalidToken, "Missing, invalid or expired wallet session token.")}
		}
		return nil
	}
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		st := t.sc.Kiron
		if p := st.Rollback(ctx, t.user, t.id); p != nil {
			_ = st.ClearRollback(ctx, t.user, t.id)
			logx.WithContext(ctx).Infof("%s bet refused: rollback arrived first", t.tag())
			t.failed(req, "bet refused: rollback arrived first")
			return callback.Fill{}, refusal{refuse(http.StatusBadRequest, errDeclined, "bet was rolled back")}
		}
		bal, rf := balanceOf(ctx, t.sc, t.user, req.Currency, true, http.StatusInternalServerError, errUnknown)
		if rf != nil {
			return callback.Fill{}, refusal{rf}
		}
		if units(bal.Yuan) < units(req.Amount) {
			t.failed(req, "insufficient funds: balance="+strconv.FormatFloat(bal.Yuan, 'f', -1, 64)+" amount="+strconv.FormatFloat(req.Amount, 'f', -1, 64))
			return callback.Fill{}, refusal{refuse(http.StatusBadRequest, errInsufficient, "Not enough funds for the debit operation")}
		}
		return callback.Fill{}, nil
	}
	e.Audit = func(r *orders.Info, _ callback.Result) { shape(r, req.GameID) }
	e.Response = body
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if t.sc.KironRounds != nil {
			if err := t.sc.KironRounds.Enqueue(ctx, t.user, t.round); err != nil {
				logx.WithContext(ctx).Infof("%s enqueue pending round failed: %v", t.tag(), err)
			}
		}
	}
	res, err := t.sc.Callback.Bet(t.ctx, e)
	if err != nil && (errors.Is(err, callback.ErrInsufficient) || strings.Contains(err.Error(), "insufficient balance")) {
		return refuse(http.StatusBadRequest, errInsufficient, "Not enough funds for the debit operation")
	}
	return t.reply(statusCreatedTxn, res, err, "withdraw failed")
}

func (t *tx) deposit(req *txnReq) any {
	res, err := t.sc.Callback.Run(t.ctx, t.event(), func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		bet, latest := t.findBet(req.BetID)
		if bet == nil {
			return t.depositWithoutBet(ctx, tx, req)
		}
		gameKey := gameKeyOf(bet, req.GameID)
		stake := bet.Amount
		settled := latest.Status == orders.StatusSettled
		var prev int64
		if settled {
			prev = latest.Amount
		}
		e := t.event()
		e.OrderKey, e.GameKey = bet.TransId, gameKey
		if settled && units(req.Amount) == 0 {
			// the payout so far stands: the answer is the balance, with the earlier reference
			bal, rf := balanceOf(ctx, t.sc, t.user, req.Currency, false, http.StatusInternalServerError, errUnknown)
			if rf != nil {
				return callback.Result{}, refusal{rf}
			}
			e.Amount = prev
			return t.row(ctx, tx, e, bal, "settle", orders.StatusSettled, latest.WalletLogId), nil
		}
		e.Amount, e.Valid, e.FailRow = prev+units(req.Amount), &stake, true
		if settled { // an order settled already is settled again: the payout so far is taken back first
			e.BeforeMoney = func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
				return callback.Fill{Undo: &prev}, nil
			}
		}
		// the wallet refusing a first settle as "not settled" is answered with the balance and no failure row
		e.FailRowUnless = func(err error) bool { return !settled && invalidStatus(err) }
		e.Audit = func(r *orders.Info, _ callback.Result) { shape(r, gameKey) }
		e.Response = body
		res, err := tx.Settle(ctx, e)
		if err != nil {
			if !settled && invalidStatus(err) {
				if bal, berr := t.f.BalanceOf(ctx, vkiron.Code, t.user, req.Currency); berr == nil {
					return callback.Result{Body: txnRsp{Balance: floorBal(bal.Yuan)}}, nil
				}
				t.failed(req, "SettleOrder failed: "+callback.Reason(err))
			}
			return callback.Result{}, err
		}
		if req.Completed {
			t.closeOtherBets(ctx, tx, bet.TransId, req.GameID)
		}
		return res, nil
	})
	return t.reply(statusCreatedTxn, res, err, "deposit failed")
}

// closeOtherBets settles the round's other open bets as lost; one the wallet refuses is skipped.
func (t *tx) closeOtherBets(ctx context.Context, tx *callback.Tx, paidBetID, fallbackGame string) {
	open, _ := t.f.Orders().OpenBets(ctx, t.user, t.round)
	for _, o := range open {
		if o.TransId == paidBetID || t.latestOf(o).Status != orders.StatusOpen {
			continue
		}
		gameKey := gameKeyOf(o, fallbackGame)
		stake := o.Amount
		e := t.event()
		e.Key, e.OrderKey, e.GameKey, e.Valid, e.Tolerate = t.id+":"+o.TransId, o.TransId, gameKey, &stake, true
		e.Audit = func(r *orders.Info, _ callback.Result) { shape(r, gameKey) }
		e.Response = body
		_, _ = tx.Settle(ctx, e)
	}
}

func (t *tx) depositWithoutBet(ctx context.Context, tx *callback.Tx, req *txnReq) (callback.Result, error) {
	if units(req.Amount) == 0 {
		bal, rf := balanceOf(ctx, t.sc, t.user, req.Currency, false, http.StatusInternalServerError, errUnknown)
		if rf != nil {
			return callback.Result{}, refusal{rf}
		}
		e := t.event()
		e.OrderKey, e.GameKey = t.id, req.GameID
		return t.row(ctx, tx, e, bal, "deposit", orders.StatusSettled, ""), nil
	}
	return t.bookPayout(ctx, tx, req.GameID, req.Amount, "deposit")
}

// Rollback is POST /transactions/rollback. No session is needed. An unknown bet is a success with no referenceId, and leaves
// a marker so a late DEBIT for it is refused.
func Rollback(ctx context.Context, sc *svc.ServiceContext, _ *types.KironBodyReq) any {
	if deny := authorize(ctx, sc); deny != nil {
		return deny
	}
	var req rollbackReq
	if !decode(ctx, &req) {
		return BadBody
	}
	req.TxnID, req.PlayerID, req.BetID = strings.TrimSpace(req.TxnID), strings.TrimSpace(req.PlayerID), strings.TrimSpace(req.BetID)
	if req.TxnID == "" || req.PlayerID == "" || req.BetID == "" {
		return BadBody
	}
	t := newTx(ctx, sc, req.PlayerID, req.TxnID, req.RoundID, req.GameID, req.Currency, req)
	logx.WithContext(ctx).Infof("%s ROLLBACK bet=%s round=%s amount=%v", t.tag(), req.BetID, req.RoundID, req.Amount)
	res, err := sc.Callback.Run(ctx, t.event(), func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		l := logx.WithContext(ctx)
		bal, rf := balanceOf(ctx, sc, t.user, req.Currency, false, http.StatusInternalServerError, errUnknown)
		if rf != nil {
			return callback.Result{}, refusal{rf}
		}
		orig, _ := t.f.Orders().ByTransID(ctx, t.user, req.BetID)
		e := t.event()
		if orig == nil || orig.TransType != "bet" {
			_ = sc.Kiron.MarkRollback(ctx, t.user, req.BetID, req.Amount)
			e.OrderKey, e.GameKey, e.Amount = t.id, req.GameID, units(req.Amount)
			return t.row(ctx, tx, e, bal, "rollback", orders.StatusCancelled, ""), nil // audit and retry idempotency
		}
		latest := t.latestOf(orig)
		gameKey := gameKeyOf(orig, req.GameID)
		if latest.Status == orders.StatusCancelled { // already rolled back under another txnId
			e.OrderKey, e.RoundID, e.GameKey, e.Amount = orig.TransId, orig.RoundID, gameKey, orig.Amount
			return t.row(ctx, tx, e, bal, "rollback", orders.StatusCancelled, latest.WalletLogId), nil
		}
		ccy := orig.Currency
		if ccy == "" {
			ccy = req.Currency
		}
		e.OrderKey, e.GameKey, e.Currency, e.Amount, e.FailRow = orig.TransId, gameKey, ccy, orig.Amount, true
		if latest.Status == orders.StatusSettled { // the payout is taken back before the stake is refunded
			prev := latest.Amount
			e.BeforeMoney = func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
				return callback.Fill{Undo: &prev}, nil
			}
		}
		e.Audit = func(r *orders.Info, _ callback.Result) {
			shape(r, gameKey)
			r.RoundID, r.Currency, r.TransType = orig.RoundID, req.Currency, "rollback"
		}
		e.Response = body
		l.Infof("%s rolling back bet %s", t.tag(), orig.TransId)
		return tx.Cancel(ctx, e)
	})
	return t.reply(http.StatusOK, res, err, "rollback failed")
}

// Rewards is POST /bonus/rewards (and /rewards): tournament and campaign prizes, no bet.
func Rewards(ctx context.Context, sc *svc.ServiceContext, _ *types.KironBodyReq) any {
	if deny := authorize(ctx, sc); deny != nil {
		return deny
	}
	var req rewardReq
	if !decode(ctx, &req) {
		return BadBody
	}
	req.TxnID, req.PlayerID = strings.TrimSpace(req.TxnID), strings.TrimSpace(req.PlayerID)
	if req.TxnID == "" || req.PlayerID == "" || req.RewardType == "" || req.Amount < 0 {
		return BadBody
	}
	t := newTx(ctx, sc, req.PlayerID, req.TxnID, req.TxnID, vkiron.RewardGameKey, req.Currency, req)
	logx.WithContext(ctx).Infof("%s REWARD type=%s title=%s amount=%v", t.tag(), req.RewardType, req.RewardTitle, req.Amount)
	return t.rewarded(ctx, vkiron.RewardGameKey, req.Amount)
}

func (t *tx) rewarded(ctx context.Context, gameKey string, amount float64) any {
	zero := int64(0)
	e := t.event()
	e.OrderKey, e.RoundNo, e.GameKey, e.Amount, e.Valid = t.id, t.round, gameKey, units(amount), &zero
	e.Find, e.NoBet, e.CancelZeroBet, e.FailRow = func(context.Context) *orders.Info { return nil }, callback.NoBetZeroBet, true, true
	e.Audit = func(r *orders.Info, _ callback.Result) { shape(r, gameKey); r.TransType = "reward" }
	e.Response = body
	res, err := t.sc.Callback.Settle(ctx, e)
	return t.reply(statusCreatedTxn, res, err, "reward failed")
}
