// Package jili holds the logic behind JILI's wallet callbacks: auth, bet, cancelBet, sessionBet and cancelSessionBet. Every
// answer is HTTP 200 {errorCode, message, username, currency, balance} (JILI wants the balance on every answer, errors and
// repeats included), except a call that fails the optional HTTP Basic check, which is HTTP 401.
//
// A /bet round is one order (key = round) with bet and settlement together. A table-game session (sessionBet) is one order
// per type-1 bet (key = round, round no = sessionId); the type-2 call settles every bet still open, paying out on the first.
// A repeated round is answered with the balance of its first answer.
package jili

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vjili "oa.98ent.com/p9/game-connector/pkg/vendors/jili"

	"github.com/zeromicro/go-zero/core/logx"
)

// JILI's operator-side error codes (manual 4.2).
const (
	codeOK          = 0
	codeAccepted    = 1 // bet, sessionBet: already accepted; cancel*: already cancelled
	codeNoBalance   = 2 // bet: not enough balance; cancel*: round not found
	codeBadParam    = 3
	codeTokenBad    = 4
	codeOther       = 5
	codeCancelRefus = 6 // cancelBet: balance too low to reverse
)

type rsp struct {
	ErrorCode int     `json:"errorCode"`
	Message   string  `json:"message,omitempty"`
	Username  string  `json:"username,omitempty"`
	Currency  string  `json:"currency,omitempty"`
	Balance   float64 `json:"balance"`
}

func send(code int, msg, user, ccy string, bal float64) rsp {
	return rsp{ErrorCode: code, Message: msg, Username: user, Currency: ccy, Balance: bal}
}

// BadBody is what a body that is not JSON gets.
var BadBody any = send(codeBadParam, "invalid request", "", "", 0)

// round, game and sessionId are 19-20 digit ids that overflow int64: they stay json.Number and are used as text.
type betReq struct {
	Token         string      `json:"token"`
	Currency      string      `json:"currency"`
	Game          json.Number `json:"game"`
	Round         json.Number `json:"round"`
	BetAmount     float64     `json:"betAmount"`
	WinloseAmount float64     `json:"winloseAmount"`
	UserID        string      `json:"userId"`
}

type sessionBetReq struct {
	Token         string      `json:"token"`
	Currency      string      `json:"currency"`
	Game          json.Number `json:"game"`
	Round         json.Number `json:"round"`
	BetAmount     float64     `json:"betAmount"`
	WinloseAmount float64     `json:"winloseAmount"`
	SessionID     json.Number `json:"sessionId"`
	Type          int         `json:"type"` // 1 = bet, 2 = settle
	UserID        string      `json:"userId"`
	Turnover      float64     `json:"turnover"`
	Preserve      float64     `json:"preserve"`
}

// decode reads the raw body into dst with the ids kept as numbers.
func decode(ctx context.Context, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(vendorhttp.Body(ctx)))
	return dec.Decode(dst) == nil
}

// unauthorized is HTTP 401 for a call that fails the optional Basic check.
var unauthorized = vendorhttp.Status{Code: http.StatusUnauthorized, Body: struct{}{}}

// basicOK checks the optional HTTP Basic credentials.
func basicOK(ctx context.Context, sc *svc.ServiceContext) bool {
	cfg, err := vendorcfg.Load[vjili.Config](ctx, sc.VendorCfg, vjili.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|jili] config unavailable, request refused: %v", err)
		return false
	}
	if cfg.CallbackUser == "" {
		return true
	}
	r := http.Request{Header: http.Header{"Authorization": {vendorhttp.Header(ctx, "Authorization")}}}
	u, p, ok := r.BasicAuth()
	return ok && constantEq(u, cfg.CallbackUser) && constantEq(p, cfg.CallbackPass)
}

// units is an amount in the wallet's minor units, rounded; lessAmt compares two amounts in them.
func units(f float64) int64     { return money.ToMinor(f) }
func lessAmt(a, b float64) bool { return units(a) < units(b) }

// ccyOr prefers the currency returned from auth: JILI binds the account to it, and its test tool sends a default (THB) in
// requests. With no session it is the currency of the request.
func ccyOr(req, sess string) string {
	if sess != "" {
		return sess
	}
	return req
}

// env is one call being served.
type env struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	st  *vjili.State
}

func newEnv(ctx context.Context, sc *svc.ServiceContext) *env {
	return &env{ctx: ctx, sc: sc, f: sc.Flow, st: sc.JILI}
}

// sendBal answers with the player's current balance (JILI wants it on every answer).
func (e *env) sendBal(code int, msg, user, ccy string) rsp {
	b, err := e.f.BalanceOf(e.ctx, vjili.Code, user, ccy)
	if err != nil {
		logx.WithContext(e.ctx).Errorf("[cb|jili|u=%s] balance query failed: %v", user, err)
		return send(codeOther, "balance query failed", user, ccy, 0)
	}
	return send(code, msg, user, ccy, b.Yuan)
}

// resolvePlayer identifies the player from the token minted at launch. A payment or cancel can arrive after the token
// expired, so it falls back to userId, which is only as safe as the callback's Basic auth and network allowlist.
func (e *env) resolvePlayer(token, userID string) (user, ccy string, ok bool) {
	if s, found := e.st.Token(e.ctx, token); found {
		return s.Username, s.Currency, true
	}
	if userID != "" {
		if _, err := e.f.BalanceOf(e.ctx, vjili.Code, userID, ""); err == nil {
			return userID, "", true
		}
	}
	return "", "", false
}

// locked runs fn under the player's wallet lock.
func (e *env) locked(user, ccy string, fn func(ctx context.Context) any) any {
	var out any
	err := e.f.WithUser(e.ctx, walletflow.ParseUsername(user), func(ctx context.Context) error {
		out = fn(ctx)
		return nil
	})
	if err != nil {
		logx.WithContext(e.ctx).Errorf("[cb|jili|u=%s] lock failed: %v", user, err)
		return send(codeOther, "lock timeout", user, ccy, 0)
	}
	return out
}

func (e *env) saveOrder(user, ccy, gameKey, transID, orderID, roundID, transType string, status int, amount, bal, balNew float64, walletLogID int64, lastInt string, req any) {
	now := time.Now()
	e.f.Orders().Save(e.ctx, &orders.Info{
		TransId: transID, OrderID: orderID, RoundID: roundID, UserID: user, GameID: gameKey, GameKey: gameKey, Amount: units(amount), Currency: ccy,
		TransType: transType, Balance: units(bal), BalanceNew: units(balNew), Status: status, IntTransId: e.sc.ID.String(), LastIntTransId: lastInt,
		WalletLogId: strconv.FormatInt(walletLogID, 10), CreateTime: now, UpdateTime: now,
	}, req, nil, "")
}

func (e *env) confirmValid(user, gameKey, orderKey string, valid float64) {
	if valid <= 0 {
		return
	}
	if err := e.f.ConfirmValid(e.ctx, walletflow.ConfirmIn{VenCode: vjili.Code, Username: user, GameKey: gameKey, OrderKey: orderKey, Valid: valid}); err != nil {
		logx.WithContext(e.ctx).Infof("[cb|jili|u=%s|k=%s] confirm valid failed (ignored): %v", user, orderKey, err)
	}
}

// accepted answers a round already processed with the balance of its first answer.
func (e *env) accepted(user, transID, ccy, msg string) (rsp, bool) {
	if o, _ := e.f.Orders().ByTransID(e.ctx, user, transID); o != nil {
		return send(codeAccepted, msg, user, ccy, money.ToYuan(o.BalanceNew)), true
	}
	return rsp{}, false
}

// Auth answers the player behind a token and the balance.
func Auth(ctx context.Context, sc *svc.ServiceContext, req *types.JiliReq) any {
	if !basicOK(ctx, sc) {
		return unauthorized
	}
	e := newEnv(ctx, sc)
	s, ok := e.st.Token(ctx, req.Token)
	if !ok {
		logx.WithContext(ctx).Infof("[cb|jili|k=%s] auth: token expired or unknown", req.ReqId)
		return send(codeTokenBad, "token expired", "", "", 0)
	}
	logx.WithContext(ctx).Infof("[cb|jili|u=%s|k=%s] auth", s.Username, req.ReqId)
	return e.sendBal(codeOK, "success", s.Username, s.Currency)
}

// Bet is a slot or fishing round: bet and settlement in one call, the round being the order key.
func Bet(ctx context.Context, sc *svc.ServiceContext, in *types.JiliReq) any {
	if !basicOK(ctx, sc) {
		return unauthorized
	}
	var req betReq
	if !decode(ctx, &req) {
		return BadBody
	}
	e := newEnv(ctx, sc)
	round, game := req.Round.String(), req.Game.String()
	if round == "" || game == "" || req.BetAmount < 0 || req.WinloseAmount < 0 {
		return send(codeBadParam, "invalid parameter", "", "", 0)
	}
	user, sessCcy, ok := e.resolvePlayer(req.Token, req.UserID)
	if !ok {
		return send(codeTokenBad, "token expired", "", "", 0)
	}
	ccy := ccyOr(req.Currency, sessCcy)
	logx.WithContext(ctx).Infof("[cb|jili|u=%s|k=%s] bet game=%s bet=%v win=%v", user, round, game, req.BetAmount, req.WinloseAmount)

	if r, dup := e.accepted(user, round, ccy, "already accepted"); dup {
		return r
	}
	if e.st.IsCancelled(ctx, user, round) {
		return e.sendBal(codeOther, "round cancelled", user, ccy)
	}
	return e.locked(user, ccy, func(ctx context.Context) any {
		l := logx.WithContext(ctx)
		if r, dup := e.accepted(user, round, ccy, "already accepted"); dup {
			return r
		}
		bal, err := e.f.BalanceOf(ctx, vjili.Code, user, ccy)
		if err != nil {
			return send(codeOther, "balance query failed", user, ccy, 0)
		}
		if lessAmt(bal.Yuan, req.BetAmount) {
			return send(codeNoBalance, "not enough balance", user, ccy, bal.Yuan)
		}
		if _, err := e.f.Bet(ctx, walletflow.BetIn{
			VenCode: vjili.Code, Username: user, GameKey: game, OrderKey: round, RoundNo: round, Currency: ccy, Amount: req.BetAmount,
		}); err != nil {
			l.Errorf("[cb|jili|u=%s|k=%s] bet create order failed: %v", user, round, err)
			return send(codeOther, "bet failed", user, ccy, bal.Yuan)
		}
		settled, err := e.f.Settle(ctx, walletflow.SettleIn{VenCode: vjili.Code, Username: user, GameKey: game, OrderKey: round, Currency: ccy, Payout: req.WinloseAmount})
		if err != nil {
			l.Errorf("[cb|jili|u=%s|k=%s] bet settle failed: %v", user, round, err)
			// void the stake so JILI's retry of the same round starts from a clean slate
			if _, cerr := e.f.Cancel(ctx, walletflow.CancelIn{VenCode: vjili.Code, Username: user, GameKey: game, OrderKey: round, Currency: ccy, Refund: req.BetAmount}); cerr != nil {
				l.Errorf("[cb|jili|u=%s|k=%s] bet compensating cancel failed: %v", user, round, cerr)
			}
			return send(codeOther, "settle failed", user, ccy, bal.Yuan)
		}
		// JILI's bet has no turnover field; the stake is the valid bet
		e.confirmValid(user, game, round, req.BetAmount)
		// the amount is the stake, so cancelBet can recover the payout as balanceNew - balance + amount
		e.saveOrder(user, ccy, game, round, round, round, "settle", orders.StatusSettled, req.BetAmount, bal.Yuan, settled.Yuan, settled.OrderID, "", req)
		return send(codeOK, "success", user, ccy, settled.Yuan)
	})
}

// CancelBet rolls back a bet (its bet and settlement).
func CancelBet(ctx context.Context, sc *svc.ServiceContext, in *types.JiliReq) any {
	if !basicOK(ctx, sc) {
		return unauthorized
	}
	var req betReq
	if !decode(ctx, &req) {
		return BadBody
	}
	e := newEnv(ctx, sc)
	round := req.Round.String()
	if round == "" {
		return send(codeBadParam, "invalid parameter", "", "", 0)
	}
	user, sessCcy, ok := e.resolvePlayer(req.Token, req.UserID)
	if !ok {
		return send(codeTokenBad, "token expired", "", "", 0)
	}
	ccy := ccyOr(req.Currency, sessCcy)
	logx.WithContext(ctx).Infof("[cb|jili|u=%s|k=%s] cancelBet", user, round)

	cancelID := round + "|cancel"
	return e.locked(user, ccy, func(ctx context.Context) any {
		l := logx.WithContext(ctx)
		if r, dup := e.accepted(user, cancelID, ccy, "already cancelled"); dup {
			return r
		}
		orig, _ := e.f.Orders().ByTransID(ctx, user, round)
		if orig == nil {
			// the cancel beat the bet (or the bet never landed): refuse the bet if it shows up later
			e.st.MarkCancelled(ctx, user, round)
			return e.sendBal(codeNoBalance, "round not found", user, ccy)
		}
		// bet orders are booked with round no == round; a round that belongs to a session is not cancellable here (it has its
		// own cancel and settle rules)
		if orig.RoundID != round {
			l.Infof("[cb|jili|u=%s|k=%s] cancelBet round belongs to session %s - refused", user, round, orig.RoundID)
			return e.sendBal(codeNoBalance, "round not found", user, ccy)
		}
		stake := money.ToYuan(orig.Amount)
		payout := money.ToYuan(orig.BalanceNew-orig.Balance) + stake
		if orig.Status == orders.StatusSettled {
			// settled: the payout must come back first, then the stake
			bal, err := e.f.BalanceOf(ctx, vjili.Code, user, ccy)
			if err != nil {
				return send(codeOther, "balance query failed", user, ccy, 0)
			}
			if lessAmt(bal.Yuan, payout) {
				return send(codeCancelRefus, "balance not enough to cancel", user, ccy, bal.Yuan)
			}
			if _, err := e.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vjili.Code, Username: user, GameKey: orig.GameKey, OrderKey: round, Currency: ccy, Amount: payout}); err != nil {
				l.Errorf("[cb|jili|u=%s|k=%s] cancelBet rollback failed: %v", user, round, err)
				return send(codeOther, "cancel failed", user, ccy, bal.Yuan)
			}
		}
		cancelled, err := e.f.Cancel(ctx, walletflow.CancelIn{VenCode: vjili.Code, Username: user, GameKey: orig.GameKey, OrderKey: round, Currency: ccy, Refund: stake})
		if err != nil {
			l.Errorf("[cb|jili|u=%s|k=%s] cancelBet cancel failed: %v", user, round, err)
			return e.sendBal(codeOther, "cancel failed", user, ccy)
		}
		e.saveOrder(user, ccy, orig.GameKey, cancelID, round, orig.RoundID, "cancel", orders.StatusCancelled, stake, 0, cancelled.Yuan, cancelled.OrderID, orig.IntTransId, req)
		return send(codeOK, "success", user, ccy, cancelled.Yuan)
	})
}

// SessionBet is a table-game call: type 1 places one bet of the session, type 2 settles the session.
func SessionBet(ctx context.Context, sc *svc.ServiceContext, in *types.JiliReq) any {
	if !basicOK(ctx, sc) {
		return unauthorized
	}
	var req sessionBetReq
	if !decode(ctx, &req) {
		return BadBody
	}
	e := newEnv(ctx, sc)
	round, sid, game := req.Round.String(), req.SessionID.String(), req.Game.String()
	if round == "" || sid == "" || game == "" || (req.Type != 1 && req.Type != 2) || req.BetAmount < 0 || req.WinloseAmount < 0 || req.Preserve < 0 {
		return send(codeBadParam, "invalid parameter", "", "", 0)
	}
	user, sessCcy, ok := e.resolvePlayer(req.Token, req.UserID)
	if !ok {
		return send(codeTokenBad, "token expired", "", "", 0)
	}
	ccy := ccyOr(req.Currency, sessCcy)
	logx.WithContext(ctx).Infof("[cb|jili|u=%s|k=%s] sessionBet sid=%s type=%d game=%s bet=%v win=%v preserve=%v", user, round, sid, req.Type, game, req.BetAmount, req.WinloseAmount, req.Preserve)

	if r, dup := e.accepted(user, round, ccy, "already accepted"); dup {
		return r
	}
	return e.locked(user, ccy, func(ctx context.Context) any {
		if r, dup := e.accepted(user, round, ccy, "already accepted"); dup {
			return r
		}
		bal, err := e.f.BalanceOf(ctx, vjili.Code, user, ccy)
		if err != nil {
			return send(codeOther, "balance query failed", user, ccy, 0)
		}
		sess := e.st.Sess(ctx, user, sid)
		if sess.GameID == "" {
			sess.GameID = game
		}
		if req.Type == 1 {
			return e.sessionBetPlace(ctx, &req, user, ccy, round, sid, game, bal.Yuan, sess)
		}
		return e.sessionBetSettle(ctx, &req, user, ccy, round, sid, game, bal.Yuan, sess)
	})
}

func (e *env) sessionBetPlace(ctx context.Context, req *sessionBetReq, user, ccy, round, sid, game string, bal float64, sess *vjili.Sess) any {
	if sess.Settled || sess.Cancel[round] {
		return send(codeOther, "session closed or bet cancelled", user, ccy, bal)
	}
	// preserve mode books the pre-deducted deposit as the stake; plain mode books betAmount
	stake := req.BetAmount
	if req.Preserve > 0 {
		stake = req.Preserve
	}
	if lessAmt(bal, stake) {
		return send(codeNoBalance, "not enough balance", user, ccy, bal)
	}
	created, err := e.f.Bet(ctx, walletflow.BetIn{VenCode: vjili.Code, Username: user, GameKey: game, OrderKey: round, RoundNo: sid, Currency: ccy, Amount: stake})
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|jili|u=%s|k=%s] sessionBet create order failed sid=%s: %v", user, round, sid, err)
		return send(codeOther, "bet failed", user, ccy, bal)
	}
	sess.Open[round] = stake
	sess.Order = append(sess.Order, round)
	e.st.SaveSess(ctx, user, sid, sess)

	e.saveOrder(user, ccy, game, round, round, sid, "bet", orders.StatusOpen, stake, bal, created.Yuan, created.OrderID, "", req)
	return send(codeOK, "success", user, ccy, created.Yuan)
}

func (e *env) sessionBetSettle(ctx context.Context, req *sessionBetReq, user, ccy, round, sid, game string, bal float64, sess *vjili.Sess) any {
	l := logx.WithContext(ctx)
	if sess.Settled {
		return send(codeOther, "session already settled", user, ccy, bal)
	}
	// the total credited back to the player: the win, plus (preserve mode) the preserve less the real bet
	credit := req.WinloseAmount
	if req.Preserve > 0 {
		credit += req.Preserve - req.BetAmount
	}
	if credit < 0 {
		return send(codeBadParam, "invalid parameter", user, ccy, bal)
	}

	last := bal
	var lastOrderID int64
	settle := func(orderKey string, stake, valid float64, first bool) bool {
		payout := 0.0
		if first && !sess.Paid {
			payout = credit
		}
		s, err := e.f.Settle(ctx, walletflow.SettleIn{VenCode: vjili.Code, Username: user, GameKey: game, OrderKey: orderKey, Currency: ccy, Payout: payout})
		if err != nil {
			l.Errorf("[cb|jili|u=%s|k=%s] sessionBet settle failed bet=%s sid=%s: %v", user, round, orderKey, sid, err)
			return false
		}
		if payout > 0 || first {
			sess.Paid = true
		}
		e.confirmValid(user, game, orderKey, valid)
		last, lastOrderID = s.Yuan, s.OrderID
		return true
	}

	// the open bets in arrival order; each settled bet is dropped from Open and saved, so a JILI retry after a partial failure
	// resumes instead of settling again
	var total float64
	firstDone := sess.Paid
	// the turnover is spread over the bet orders, capped by each order's stake (confirm valid rejects a valid amount above the
	// order amount)
	remaining := req.Turnover
	for _, r := range sess.Order {
		stake, open := sess.Open[r]
		if !open {
			continue
		}
		valid := math.Min(remaining, stake)
		if !settle(r, stake, valid, !firstDone) {
			e.st.SaveSess(ctx, user, sid, sess)
			return send(codeOther, "settle failed", user, ccy, last)
		}
		remaining -= valid
		firstDone = true
		total += stake
		delete(sess.Open, r)
	}
	if total == 0 && !sess.Paid && credit > 0 {
		// nothing was booked for this session (the bet was refused, or every bet was cancelled), so there is no reservation to
		// pay out against: never credit. JILI retries and then flags it to the operator for a manual reconcile.
		l.Errorf("[cb|jili|u=%s|k=%s] sessionBet settle with no open bet sid=%s credit=%v - refused", user, round, sid, credit)
		return send(codeOther, "no bet booked for session", user, ccy, bal)
	}

	sess.Settled = true
	e.st.SaveSess(ctx, user, sid, sess)
	// the settle call's own record: idempotency for JILI's retry, and the audit row
	e.saveOrder(user, ccy, game, round, round, sid, "settle", orders.StatusSettled, total, bal, last, lastOrderID, "", req)
	return send(codeOK, "success", user, ccy, last)
}

// CancelSessionBet cancels one type-1 bet (its own order) before the session settles.
func CancelSessionBet(ctx context.Context, sc *svc.ServiceContext, in *types.JiliReq) any {
	if !basicOK(ctx, sc) {
		return unauthorized
	}
	var req sessionBetReq
	if !decode(ctx, &req) {
		return BadBody
	}
	e := newEnv(ctx, sc)
	round, sid := req.Round.String(), req.SessionID.String()
	if round == "" || sid == "" {
		return send(codeBadParam, "invalid parameter", "", "", 0)
	}
	user, sessCcy, ok := e.resolvePlayer(req.Token, req.UserID)
	if !ok {
		return send(codeTokenBad, "token expired", "", "", 0)
	}
	ccy := ccyOr(req.Currency, sessCcy)
	logx.WithContext(ctx).Infof("[cb|jili|u=%s|k=%s] cancelSessionBet sid=%s", user, round, sid)

	cancelID := round + "|cancel"
	return e.locked(user, ccy, func(ctx context.Context) any {
		if r, dup := e.accepted(user, cancelID, ccy, "already cancelled"); dup {
			return r
		}
		sess := e.st.Sess(ctx, user, sid)
		if sess.Settled {
			// a type-1 cancel after the settlement must be rejected (manual 4.2.8)
			return e.sendBal(codeOther, "session already settled", user, ccy)
		}
		orig, _ := e.f.Orders().ByTransID(ctx, user, round)
		if orig == nil {
			// the cancel beat its bet: refuse the bet if it arrives later
			sess.Cancel[round] = true
			e.st.SaveSess(ctx, user, sid, sess)
			return e.sendBal(codeNoBalance, "round not found", user, ccy)
		}
		// The bet must belong to this session. A round under another session id (possibly settled already) must never be
		// cancelled from here: cancelling a settled order leaves its settle fields stale and refunds a stake already paid out.
		if orig.RoundID != sid {
			logx.WithContext(ctx).Infof("[cb|jili|u=%s|k=%s] cancelSessionBet sid=%s does not match booked session %s - refused", user, round, sid, orig.RoundID)
			return e.sendBal(codeNoBalance, "round not found", user, ccy)
		}
		stake := money.ToYuan(orig.Amount) // the preserve in preserve mode, betAmount otherwise
		cancelled, err := e.f.Cancel(ctx, walletflow.CancelIn{VenCode: vjili.Code, Username: user, GameKey: orig.GameKey, OrderKey: round, Currency: ccy, Refund: stake})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|jili|u=%s|k=%s] cancelSessionBet cancel failed sid=%s: %v", user, round, sid, err)
			return e.sendBal(codeOther, "cancel failed", user, ccy)
		}
		delete(sess.Open, round)
		sess.Cancel[round] = true
		e.st.SaveSess(ctx, user, sid, sess)
		e.saveOrder(user, ccy, orig.GameKey, cancelID, round, sid, "cancel", orders.StatusCancelled, stake, 0, cancelled.Yuan, cancelled.OrderID, orig.IntTransId, req)
		return send(codeOK, "success", user, ccy, cancelled.Yuan)
	})
}

func constantEq(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
