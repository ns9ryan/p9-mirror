// Package vivo holds the logic behind Vivo Gaming's (VGS) seamless wallet callbacks: Authenticate, GetBalance, GetStatus and
// ChangeBalance. Each is a GET (answered in XML) or a POST (answered in JSON); every call carries an MD5 hash of its fields and
// the shared hash key. A failure is RESULT=FAILED with a code: 299 a win with no valid bet, 300 insufficient funds, 301
// operation failed, 302 transaction never processed, 310 wrong user id, 399 internal error, 400 invalid token, 500 invalid hash.
//
// A round (table + round id) is one wallet order: the first BET opens it (order key = its transactionId), later BETs of the round
// are appended onto it, and the WIN settles it. TIP is a debit; BONUS_WIN and promo wins are plain credits; CANCELED_BET refunds a
// BET Vivo could not confirm.
package vivo

import (
	"context"
	"errors"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vv "oa.98ent.com/p9/game-connector/pkg/vendors/vivo"

	"github.com/zeromicro/go-zero/core/logx"
)

// Vivo's error codes.
const (
	codeWinWithoutBet = 299
	codeInsufficient  = 300
	codeOpFailed      = 301
	codeTxnNotFound   = 302
	codeBadUser       = 310
	codeInternal      = 399
	codeBadToken      = 400
	codeBadHash       = 500
)

// The transaction types.
const (
	trnBet         = "BET"
	trnTip         = "TIP"
	trnWin         = "WIN"
	trnBonusWin    = "BONUS_WIN"
	trnCanceledBet = "CANCELED_BET"
)

var tableIDRe = regexp.MustCompile(`(?i)TableID=(\d+)`)

func loginName(userID int64) string { return "user" + strconv.FormatInt(userID, 10) }

// ecTxnID turns the stored id into Vivo's numeric ecSystemTransactionId.
func ecTxnID(intTransID string) int64 {
	n, _ := strconv.ParseInt(intTransID, 10, 64)
	return n
}

func orErr(err error) error {
	if err != nil {
		return err
	}
	return errors.New("empty wallet response")
}

// hashKey loads the hash key; "" when the config is unavailable (every hash check then fails).
func hashKey(ctx context.Context, sc *svc.ServiceContext) string {
	cfg, err := vendorcfg.Load[vv.Config](ctx, sc.VendorCfg, vv.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|vivo] config unavailable, request refused: %v", err)
		return ""
	}
	return cfg.HashKey
}

// Authenticate checks the launch token and answers the player's id, currency and balance. Hash: token + hashKey.
func Authenticate(ctx context.Context, sc *svc.ServiceContext, p *vv.Params) vv.Reply {
	if !vv.HashOK(p, hashKey(ctx, sc), "token") {
		logx.WithContext(ctx).Infof("[cb|vivo|k=%s] authenticate invalid hash", p.Get("token"))
		return vv.Fail(codeBadHash, true)
	}
	token := p.Get("token")
	info, err := sc.Vivo.Token(ctx, token)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|vivo] authenticate token lookup failed: %v", err)
		return vv.Fail(codeInternal, true)
	}
	if info == nil {
		return vv.Fail(codeBadToken, true)
	}
	uid, err := strconv.ParseInt(info.UserID, 10, 64)
	if err != nil {
		return vv.Fail(codeBadToken, true)
	}
	bal, err := sc.Flow.BalanceOf(ctx, vv.Code, loginName(uid), "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|vivo|u=%s] authenticate balance failed: %v", info.UserID, err)
		return vv.Fail(codeInternal, true)
	}
	sid, err := vv.NewSessionID()
	if err != nil {
		return vv.Fail(codeInternal, true)
	}
	if err := sc.Vivo.SaveSession(ctx, sid, *info); err != nil {
		logx.WithContext(ctx).Errorf("[cb|vivo|u=%s] authenticate save session failed: %v", info.UserID, err)
		return vv.Fail(codeInternal, true)
	}
	if !info.Lobby { // a direct-table token is single use
		_ = sc.Vivo.RemoveToken(ctx, token)
	}
	fields := []vv.Field{vv.Str("userId", info.UserID)}
	if info.Name != "" {
		fields = append(fields, vv.Str("userName", info.Name))
	}
	fields = append(fields, vv.Str("currency", bal.Currency), vv.Money("balance", money.FloorBal(bal.Yuan, 2)), vv.Str("gameSessionId", sid))
	return vv.OK(fields...)
}

// GetBalance answers the player's balance. Hash: userId + hashKey.
func GetBalance(ctx context.Context, sc *svc.ServiceContext, p *vv.Params) vv.Reply {
	if !vv.HashOK(p, hashKey(ctx, sc), "userId") {
		return vv.Fail(codeBadHash, true)
	}
	uid, err := strconv.ParseInt(p.Get("userId"), 10, 64)
	if err != nil || uid <= 0 {
		return vv.Fail(codeBadUser, true)
	}
	bal, err := sc.Flow.BalanceOf(ctx, vv.Code, loginName(uid), "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|vivo|u=%d] getBalance failed: %v", uid, err)
		return vv.Fail(codeBadUser, true)
	}
	return vv.OK(vv.Money("balance", money.FloorBal(bal.Yuan, 2)))
}

// GetStatus reports whether a ChangeBalance transaction was processed (302: never, so Vivo will not issue a CANCELED_BET).
// Hash: userId + casinoTransactionId + hashKey.
func GetStatus(ctx context.Context, sc *svc.ServiceContext, p *vv.Params) vv.Reply {
	if !vv.HashOK(p, hashKey(ctx, sc), "userId", "casinoTransactionId") {
		return vv.Fail(codeBadHash, false)
	}
	uid, err := strconv.ParseInt(p.Get("userId"), 10, 64)
	if err != nil || uid <= 0 {
		return vv.Fail(codeBadUser, false)
	}
	txn := p.Get("casinoTransactionId")
	if txn == "" {
		return vv.Fail(codeTxnNotFound, false)
	}
	order, err := sc.Flow.Orders().ByTransID(ctx, loginName(uid), txn)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|vivo|u=%d|k=%s] getStatus lookup failed: %v", uid, txn, err)
		return vv.Fail(codeBadHash, false) // transient: Vivo retries on anything but 302
	}
	if order == nil {
		return vv.Fail(codeTxnNotFound, false)
	}
	return vv.OK(vv.Int("ecSystemTransactionId", ecTxnID(order.IntTransId)))
}

// ChangeBalance books BET / TIP (debits) and WIN / BONUS_WIN / CANCELED_BET (credits).
// Hash: userId + amount + trnType + trnDescription + roundId + gameId + history + hashKey.
func ChangeBalance(ctx context.Context, sc *svc.ServiceContext, p *vv.Params) vv.Reply {
	l := logx.WithContext(ctx)
	if !vv.HashOK(p, hashKey(ctx, sc), "userId", "amount", "trnType", "trnDescription", "roundId", "gameId", "history") {
		l.Infof("[cb|vivo|k=%s] changeBalance invalid hash", p.Get("transactionId"))
		return vv.Fail(codeBadHash, false)
	}
	uid, err := strconv.ParseInt(p.Get("userId"), 10, 64)
	if err != nil || uid <= 0 {
		return vv.Fail(codeBadUser, false)
	}
	trnType := strings.ToUpper(strings.TrimSpace(p.Get("trnType")))
	txn := strings.TrimSpace(p.Get("transactionId"))
	gameID := strings.TrimSpace(p.Get("gameId"))
	roundID := strings.TrimSpace(p.Get("roundId"))
	amount, aerr := strconv.ParseFloat(strings.TrimSpace(p.Get("amount")), 64)
	if txn == "" || gameID == "" || aerr != nil || math.IsNaN(amount) || math.IsInf(amount, 0) || amount < 0 {
		l.Infof("[cb|vivo|u=%d|k=%s] changeBalance bad params amount=%q gameId=%q", uid, txn, p.Get("amount"), gameID)
		return vv.Fail(codeOpFailed, false)
	}
	switch trnType {
	case trnBet, trnTip, trnWin, trnBonusWin, trnCanceledBet:
	default:
		return vv.Fail(codeOpFailed, false)
	}
	tableID := strings.TrimSpace(p.Get("tableId"))
	if tableID == "" {
		if m := tableIDRe.FindStringSubmatch(p.Get("trnDescription")); m != nil {
			tableID = m[1]
		}
	}
	// round ids are unique only per table, so the round key includes the table
	rk := tableID + "_" + roundID
	userIDStr := strconv.FormatInt(uid, 10)

	// The session check (the hash and the session are two of Vivo's three recommended controls). Debits need a live session;
	// credits may arrive after it expired, but a session that is there must match.
	if sid := p.Get("sessionId"); sid != "" || trnType == trnBet || trnType == trnTip {
		sess, serr := sc.Vivo.Session(ctx, sid)
		if serr != nil {
			l.Errorf("[cb|vivo|u=%d|k=%s] session lookup failed: %v", uid, txn, serr)
			return vv.Fail(codeInternal, false)
		}
		if sess == nil && (trnType == trnBet || trnType == trnTip) {
			l.Infof("[cb|vivo|u=%d|k=%s] %s with unknown session", uid, txn, trnType)
			return vv.Fail(codeBadHash, false)
		}
		if sess != nil && sess.UserID != userIDStr {
			l.Infof("[cb|vivo|u=%d|k=%s] session belongs to another user", uid, txn)
			return vv.Fail(codeBadUser, false)
		}
	}
	account := loginName(uid)
	f := sc.Flow
	// idempotency: Vivo sends WIN and CANCELED_BET again until they are approved
	repeat := func(ctx context.Context) (vv.Reply, bool) {
		if ex, _ := f.Orders().ByTransID(ctx, account, txn); ex != nil {
			return vv.OK(vv.Int("ecSystemTransactionId", ecTxnID(ex.IntTransId)), vv.Money("balance", money.FloorBal(money.ToYuan(ex.BalanceNew), 2))), true
		}
		return vv.Reply{}, false
	}
	if r, ok := repeat(ctx); ok {
		return r
	}
	var out vv.Reply
	err = f.WithUser(ctx, uid, func(ctx context.Context) error {
		if r, ok := repeat(ctx); ok {
			out = r
			return nil
		}
		bal, err := f.BalanceOf(ctx, vv.Code, account, "")
		if err != nil {
			l.Errorf("[cb|vivo|u=%d|k=%s] balance failed: %v", uid, txn, err)
			out = vv.Fail(codeBadUser, false)
			return nil
		}
		rr, err := sc.Vivo.Round(ctx, account, rk)
		if err != nil {
			l.Errorf("[cb|vivo|u=%d|k=%s] round lookup failed: %v", uid, txn, err)
			out = vv.Fail(codeInternal, false)
			return nil
		}
		h := &txCtx{ctx: ctx, sc: sc, f: f, p: p, account: account, uid: uid, txn: txn, gameID: gameID, roundKey: rk, amount: amount, bal: bal, round: rr}
		switch trnType {
		case trnBet:
			out = h.bet()
		case trnTip:
			out = h.tip()
		case trnWin, trnBonusWin:
			out = h.win(trnType)
		case trnCanceledBet:
			out = h.cancel()
		}
		return nil
	})
	if err != nil {
		l.Errorf("[cb|vivo|u=%d|k=%s] acquire lock failed: %v", uid, txn, err)
		return vv.Fail(codeInternal, false)
	}
	return out
}

// txCtx carries one validated ChangeBalance call through the per-type handlers.
type txCtx struct {
	ctx      context.Context
	sc       *svc.ServiceContext
	f        *walletflow.Flow
	p        *vv.Params
	account  string
	uid      int64
	txn      string
	gameID   string
	roundKey string
	amount   float64
	bal      *walletflow.Balance // before this call
	round    *vv.Round
}

func (h *txCtx) tag() string {
	return "[cb|vivo|u=" + strconv.FormatInt(h.uid, 10) + "|k=" + h.txn + "]"
}

// done books the transaction for idempotency and GetStatus and answers OK.
func (h *txCtx) done(transType string, status int, orderID string, balAfter float64, minorAfter int64, walletLogID int64) vv.Reply {
	sfid := h.sc.ID.String()
	rsp := map[string]any{"ecSystemTransactionId": sfid, "balance": money.FloorBal(balAfter, 2)}
	logID := ""
	if walletLogID != 0 {
		logID = strconv.FormatInt(walletLogID, 10)
	}
	now := time.Now()
	h.f.Orders().Save(h.ctx, &orders.Info{
		TransId: h.txn, OrderID: orderID, UserID: h.account, RoundID: h.roundKey, GameID: h.gameID, Amount: money.ToMinor(h.amount), TransType: transType,
		Balance: h.bal.Minor, BalanceNew: minorAfter, IntTransId: sfid, WalletLogId: logID, Status: status, CreateTime: now, UpdateTime: now,
	}, h.p.Values(), rsp, "")
	return vv.OK(vv.Int("ecSystemTransactionId", ecTxnID(sfid)), vv.Money("balance", money.FloorBal(balAfter, 2)))
}

// walletFail answers a failed wallet mutation, mapping insufficient funds to code 300.
func (h *txCtx) walletFail(op string, err error) vv.Reply {
	logx.WithContext(h.ctx).Errorf("%s %s failed: %v", h.tag(), op, err)
	h.f.Orders().Failed(h.ctx, &orders.Info{UserID: h.account, RoundID: h.roundKey, TransId: h.txn, IntTransId: h.sc.ID.String(), CreateTime: time.Now()}, h.p.Values(), op+" failed: "+err.Error())
	if walletflow.IsInsufficientBalance(err) || strings.Contains(err.Error(), "insufficient balance") {
		return vv.Fail(codeInsufficient, false)
	}
	return vv.Fail(codeInternal, false)
}

func (h *txCtx) saveRound(rr *vv.Round) {
	if err := h.sc.Vivo.SaveRound(h.ctx, h.account, h.roundKey, rr); err != nil {
		logx.WithContext(h.ctx).Errorf("%s save round failed: %v", h.tag(), err)
	}
}

func (h *txCtx) bet() vv.Reply {
	if h.amount <= 0 {
		return vv.Fail(codeOpFailed, false)
	}
	if h.bal.Yuan < h.amount {
		return vv.Fail(codeInsufficient, false)
	}
	rr := h.round
	var after *walletflow.Balance
	switch {
	case rr == nil:
		created, err := h.f.Bet(h.ctx, walletflow.BetIn{VenCode: vv.Code, Username: h.account, GameKey: h.gameID, OrderKey: h.txn, RoundNo: h.roundKey, Amount: h.amount})
		if err != nil {
			return h.walletFail("CreateOrder", err)
		}
		rr = &vv.Round{Head: h.txn, GameID: h.gameID, Total: h.amount, Legs: map[string]float64{h.txn: h.amount}, Canceled: map[string]bool{}}
		after = created
	case rr.Settled || rr.Closed:
		logx.WithContext(h.ctx).Infof("%s BET on finished round %s", h.tag(), h.roundKey)
		return vv.Fail(codeOpFailed, false)
	default:
		appended, err := h.f.Append(h.ctx, walletflow.AppendIn{VenCode: vv.Code, Username: h.account, GameKey: rr.GameID, OrderKey: rr.Head, RoundNo: h.roundKey, Category: 1, Extra: h.amount})
		if err != nil {
			return h.walletFail("AppendBet", err)
		}
		rr.Total += h.amount
		rr.Legs[h.txn] = h.amount
		after = appended
	}
	h.saveRound(rr)
	return h.done("bet", orders.StatusOpen, rr.Head, after.Yuan, after.Minor, after.OrderID)
}

func (h *txCtx) tip() vv.Reply {
	if h.amount <= 0 {
		return vv.Fail(codeOpFailed, false)
	}
	if h.bal.Yuan < h.amount {
		return vv.Fail(codeInsufficient, false)
	}
	res, err := h.f.Direct(h.ctx, walletflow.DirectIn{VenCode: vv.Code, Username: h.account, GameKey: h.gameID, OrderKey: h.txn, RoundNo: h.roundKey, Amount: -h.amount})
	if err != nil {
		return h.walletFail("DirectDebit", err)
	}
	return h.done("tip", orders.StatusSettled, h.txn, res.Yuan, res.Minor, res.OrderID)
}

func (h *txCtx) win(trnType string) vv.Reply {
	rr := h.round
	promo := trnType == trnBonusWin || strings.HasPrefix(strings.ToLower(strings.TrimSpace(h.p.Get("history"))), "promo")
	switch {
	case !promo && rr != nil && !rr.Settled && !rr.Closed:
		return h.settle(rr)
	case promo || (rr != nil && rr.Settled):
		// BONUS_WIN, promo and tournament wins, and the extra wins of a round settled already (a split blackjack hand, say): a plain
		// credit, with no order to settle
		return h.credit()
	default:
		// a WIN for a round with no valid BET (or a cancelled round)
		logx.WithContext(h.ctx).Infof("%s WIN without valid bet round=%s", h.tag(), h.roundKey)
		return vv.Fail(codeWinWithoutBet, false)
	}
}

func (h *txCtx) markSettled(rr *vv.Round) {
	rr.Settled = true
	rr.Paid = h.amount
	h.saveRound(rr)
}

func (h *txCtx) settle(rr *vv.Round) vv.Reply {
	st, err := h.f.Settle(h.ctx, walletflow.SettleIn{VenCode: vv.Code, Username: h.account, GameKey: rr.GameID, OrderKey: rr.Head, Payout: h.amount})
	if err != nil {
		if errors.Is(err, wallet.ErrInvalidOrderStatus) {
			// settled already (a retry that raced the round state): success with the current balance
			h.markSettled(rr)
			return h.done("settle", orders.StatusSettled, rr.Head, h.bal.Yuan, h.bal.Minor, 0)
		}
		return h.walletFail("SettleOrder", orErr(err))
	}
	h.markSettled(rr)
	valid := math.Max(rr.Total-rr.CanceledAmt, 0)
	if err := h.f.ConfirmValid(h.ctx, walletflow.ConfirmIn{VenCode: vv.Code, Username: h.account, GameKey: rr.GameID, OrderKey: rr.Head, Valid: valid, BetCap: rr.Total}); err != nil {
		logx.WithContext(h.ctx).Infof("%s confirm valid failed (ignored): %v", h.tag(), err)
	}
	return h.done("settle", orders.StatusSettled, rr.Head, st.Yuan, st.Minor, st.OrderID)
}

// credit books a standalone credit (a promo, a bonus, an extra win); a zero amount is only acknowledged.
func (h *txCtx) credit() vv.Reply {
	if h.amount == 0 {
		return h.done("credit", orders.StatusSettled, h.txn, h.bal.Yuan, h.bal.Minor, 0)
	}
	res, err := h.f.Direct(h.ctx, walletflow.DirectIn{VenCode: vv.Code, Username: h.account, GameKey: h.gameID, OrderKey: h.txn, RoundNo: h.roundKey, Amount: h.amount})
	if err != nil {
		return h.walletFail("DirectCredit", err)
	}
	return h.done("credit", orders.StatusSettled, h.txn, res.Yuan, res.Minor, res.OrderID)
}

// cancel refunds a BET that Vivo could not confirm. If it was the round's only live bet the wallet order is cancelled; if other
// bets remain (a cancelled DOUBLE, say) the leg is refunded as a credit.
func (h *txCtx) cancel() vv.Reply {
	rr := h.round
	if rr == nil || rr.Closed || rr.Settled || h.amount <= 0 {
		logx.WithContext(h.ctx).Infof("%s CANCELED_BET without cancelable bet round=%s", h.tag(), h.roundKey)
		h.f.Orders().Failed(h.ctx, &orders.Info{UserID: h.account, RoundID: h.roundKey, TransId: h.txn, IntTransId: h.sc.ID.String(), CreateTime: time.Now()}, h.p.Values(), "CANCELED_BET without cancelable bet")
		return vv.Fail(codeWinWithoutBet, false)
	}
	// Vivo does not echo the original transactionId: the leg is matched by amount
	legs := make([]string, 0, len(rr.Legs))
	for k := range rr.Legs {
		legs = append(legs, k)
	}
	sort.Strings(legs)
	leg, active := "", 0
	for _, k := range legs {
		if rr.Canceled[k] {
			continue
		}
		active++
		if leg == "" && math.Abs(rr.Legs[k]-h.amount) < 0.005 {
			leg = k
		}
	}
	if leg == "" {
		logx.WithContext(h.ctx).Infof("%s CANCELED_BET matches no open bet leg round=%s", h.tag(), h.roundKey)
		h.f.Orders().Failed(h.ctx, &orders.Info{UserID: h.account, RoundID: h.roundKey, TransId: h.txn, IntTransId: h.sc.ID.String(), CreateTime: time.Now()}, h.p.Values(), "CANCELED_BET matches no open leg")
		return vv.Fail(codeWinWithoutBet, false)
	}
	var after *walletflow.Balance
	if active == 1 {
		cr, err := h.f.Cancel(h.ctx, walletflow.CancelIn{VenCode: vv.Code, Username: h.account, GameKey: rr.GameID, OrderKey: rr.Head, Refund: h.amount})
		if err != nil {
			return h.walletFail("CancelOrder", err)
		}
		rr.Closed = true
		after = cr
		if err := h.f.ConfirmValid(h.ctx, walletflow.ConfirmIn{VenCode: vv.Code, Username: h.account, GameKey: rr.GameID, OrderKey: rr.Head, Valid: 0}); err != nil {
			logx.WithContext(h.ctx).Infof("%s confirm valid (cancel) failed (ignored): %v", h.tag(), err)
		}
	} else {
		dc, err := h.f.Direct(h.ctx, walletflow.DirectIn{VenCode: vv.Code, Username: h.account, GameKey: rr.GameID, OrderKey: h.txn, RoundNo: h.roundKey, Amount: h.amount})
		if err != nil {
			return h.walletFail("DirectCredit", err)
		}
		after = dc
	}
	rr.Canceled[leg] = true
	rr.CanceledAmt += h.amount
	h.saveRound(rr)
	return h.done("cancel", orders.StatusCancelled, rr.Head, after.Yuan, after.Minor, after.OrderID)
}
