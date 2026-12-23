// Package luckoai holds the logic behind LuckoAI's wallet callbacks: balance, bet and payout.
//
// Every answer is HTTP 200 {"code":..,"msg":..,"data":..}; 200 is success. A bet is the order bet_txn_id, kept
// in the order list under the player's "user<id>" name (the legacy key), so a resent call is recognised.
package luckoai

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vlk "oa.98ent.com/p9/game-connector/pkg/vendors/luckoai"

	"github.com/zeromicro/go-zero/core/logx"
)

// LuckoAI answer codes.
const (
	codeOK           = 200
	codeInternal     = 800100
	codeParam        = 408000
	codeSign         = 600100
	codeUserNotFound = 800101
	codeInsufficient = 800105
	codeBetFailed    = 800106
	codePayoutFailed = 800109
)

type resp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data"`
}

type balanceData struct {
	Balance  string `json:"balance"`
	Currency string `json:"currency"`
}

func fail(code int, msg string) resp { return resp{Code: code, Msg: msg} }

func success(yuan float64, ccy string) resp {
	return resp{Code: codeOK, Msg: "success", Data: balanceData{Balance: strconv.FormatFloat(yuan, 'f', -1, 64), Currency: ccy}}
}

// BadBody is what a request that cannot be read gets.
var BadBody = fail(codeParam, "invalid request body")

// The fields each call signs; LuckoAI signs what the call carries and nothing else.
var (
	balanceFields = []string{"agent_id", "user_id", "currency", "timestamp"}
	betFields     = []string{"agent_id", "user_id", "game_id", "inst_id", "shoe_id", "round_id", "bet_txn_id", "bet_amount", "bet_time", "currency", "timestamp"}
	payoutFields  = []string{"agent_id", "user_id", "game_id", "inst_id", "shoe_id", "round_id", "bet_txn_id", "win_amount", "pay_out_time", "currency", "timestamp"}
)

func itoa(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

// signParams is the request's fields, by their wire names, as the signature sees them. A number that is present is
// signed even when it is 0.
func signParams(r *types.LuckoReq, fields []string) map[string]string {
	all := map[string]string{
		"agent_id": r.AgentId, "user_id": r.UserId, "game_id": r.GameId, "inst_id": r.InstId, "shoe_id": itoa(r.ShoeId),
		"round_id": itoa(r.RoundId), "bet_txn_id": r.BetTxnId, "bet_amount": r.BetAmount, "bet_time": itoa(r.BetTime),
		"win_amount": r.WinAmount, "pay_out_time": itoa(r.PayOutTime), "currency": r.Currency, "timestamp": itoa(r.Timestamp),
	}
	out := make(map[string]string, len(fields))
	for _, f := range fields {
		out[f] = all[f]
	}
	return out
}

// userName is the player's name in the order list: "user<id>" whatever form the caller sends it in.
func userName(userID string) string {
	return "user" + strconv.FormatInt(walletflow.ParseUsername(userID), 10)
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

type handler struct {
	sc   *svc.ServiceContext
	f    *walletflow.Flow
	req  *types.LuckoReq
	user string // userName(req.UserId)
}

func (h handler) tag() string { return "[cb|luckoai|u=" + h.user + "|k=" + h.req.BetTxnId + "]" }

func (h handler) gameKey() string { return h.req.GameId + "-" + h.req.InstId }

// begin checks the signature of a call and returns its handler, or the answer to give instead.
func begin(ctx context.Context, sc *svc.ServiceContext, req *types.LuckoReq, fields []string) (handler, *resp) {
	cfg, err := vendorcfg.Load[vlk.Config](ctx, sc.VendorCfg, vlk.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|luckoai] no config: %v", err)
		r := fail(codeInternal, "service not configured")
		return handler{}, &r
	}
	if !vlk.VerifySign(signParams(req, fields), cfg.SecretKey, req.Sign) {
		logx.WithContext(ctx).Errorf("[cb|luckoai|u=%s|k=%s] invalid sign", req.UserId, req.BetTxnId)
		r := fail(codeSign, "invalid sign")
		return handler{}, &r
	}
	return handler{sc: sc, f: sc.Flow, req: req, user: userName(req.UserId)}, nil
}

// missing is the first required field that is empty, or "".
func missing(pairs ...any) string {
	for i := 0; i+1 < len(pairs); i += 2 {
		switch v := pairs[i+1].(type) {
		case string:
			if blank(v) {
				return pairs[i].(string)
			}
		case *int:
			if v == nil {
				return pairs[i].(string)
			}
		}
	}
	return ""
}

// ---- balance --------------------------------------------------------------------------------------

func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.LuckoReq) any {
	if f := missing("agent_id", req.AgentId, "user_id", req.UserId, "currency", req.Currency); f != "" {
		return fail(codeParam, f+" cannot be empty")
	}
	h, refused := begin(ctx, sc, req, balanceFields)
	if refused != nil {
		return *refused
	}
	b, err := h.f.BalanceOf(ctx, vlk.Code, h.user, req.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s balance failed: %v", h.tag(), err)
		return fail(codeInternal, "balance query failed")
	}
	if b.Code != int32(wallet.Code_SUCCESS) {
		return fail(codeUserNotFound, "username not found")
	}
	return success(b.Yuan, req.Currency)
}

// ---- bet and payout -------------------------------------------------------------------------------

// refusal is an answer given before any money moves: a missing field, a bad signature, a bad amount.
type refusal struct{ r resp }

func (e *refusal) Error() string { return e.r.Msg }

func refuse(code int, msg string) error { return &refusal{fail(code, msg)} }

// job is a bet or payout after the checks: its handler, the amount read, and which call it is.
type job struct {
	h      handler
	amount float64
	payout bool
}

// BetWallet and PayoutWallet are LuckoAI's side of a money callback (handler/callback.Vendor): the field and signature
// checks, and the replies.
type (
	BetWallet    struct{}
	PayoutWallet struct{}
)

func (BetWallet) Open(ctx context.Context, sc *svc.ServiceContext, req *types.LuckoReq) (*job, error) {
	if f := missing("user_id", req.UserId, "currency", req.Currency, "inst_id", req.InstId, "shoe_id", req.ShoeId, "round_id", req.RoundId,
		"bet_txn_id", req.BetTxnId, "bet_time", req.BetTime, "bet_amount", req.BetAmount, "timestamp", req.Timestamp); f != "" {
		return nil, refuse(codeParam, f+" cannot be empty")
	}
	h, refused := begin(ctx, sc, req, betFields)
	if refused != nil {
		return nil, &refusal{*refused}
	}
	stake, err := strconv.ParseFloat(req.BetAmount, 64)
	if err != nil || stake < 0 {
		return nil, refuse(codeParam, "invalid bet_amount")
	}
	return &job{h: h, amount: stake}, nil
}

func (PayoutWallet) Open(ctx context.Context, sc *svc.ServiceContext, req *types.LuckoReq) (*job, error) {
	if f := missing("user_id", req.UserId, "currency", req.Currency, "inst_id", req.InstId, "shoe_id", req.ShoeId, "round_id", req.RoundId,
		"bet_txn_id", req.BetTxnId, "pay_out_time", req.PayOutTime, "win_amount", req.WinAmount, "timestamp", req.Timestamp); f != "" {
		return nil, refuse(codeParam, f+" cannot be empty")
	}
	// The legacy gateway did not check the signature here, which let anyone who knew a bet id credit a player. It
	// is checked like every other call now.
	h, refused := begin(ctx, sc, req, payoutFields)
	if refused != nil {
		return nil, &refusal{*refused}
	}
	win, err := strconv.ParseFloat(req.WinAmount, 64)
	if err != nil || win < 0 {
		return nil, refuse(codeParam, "invalid win_amount")
	}
	return &job{h: h, amount: win, payout: true}, nil
}

func (BetWallet) Reply(_ context.Context, j *job, res callback.Result, err error) any {
	return reply(j, res, err)
}

func (PayoutWallet) Reply(_ context.Context, j *job, res callback.Result, err error) any {
	return reply(j, res, err)
}

// reply answers a resent call with the balance its first answer left.
func reply(j *job, res callback.Result, err error) any {
	var ref *refusal
	switch {
	case errors.As(err, &ref):
		return ref.r
	case errors.Is(err, callback.ErrLock):
		return fail(codeInternal, "lock failed")
	case err != nil && j.payout:
		return fail(codePayoutFailed, "payout failed")
	case errors.Is(err, callback.ErrInsufficient):
		return fail(codeInsufficient, "insufficient balance")
	case err != nil:
		return fail(codeBetFailed, "bet failed")
	case res.Duplicate:
		return success(money.ToYuan(res.Row.BalanceNew), j.h.req.Currency)
	}
	return success(res.After.Yuan, j.h.req.Currency)
}

// event is what bet and payout have in common: the bet's txn id is the order, the order-list entry and the
// duplicate check.
func (j *job) event(amount int64) callback.Event {
	r := j.h.req
	return callback.Event{
		Vendor: vlk.Code, Account: j.h.user, Key: r.BetTxnId, OrderKey: r.BetTxnId, RoundID: itoa(r.RoundId), RoundNo: itoa(r.RoundId),
		GameKey: j.h.gameKey(), Currency: r.Currency, Amount: amount, Request: r,
	}
}

func Bet(ctx context.Context, sc *svc.ServiceContext, j *job) (callback.Result, error) {
	r := j.h.req
	e := j.event(money.ToMinor(j.amount))
	e.FailRow = true
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.GameID, row.ShoeID, row.Balance = j.h.gameKey(), itoa(r.ShoeId), res.After.Minor+e.Amount
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) { j.h.queueOpen(ctx) }
	return sc.Callback.Bet(ctx, e)
}

func Payout(ctx context.Context, sc *svc.ServiceContext, j *job) (callback.Result, error) {
	h, r := j.h, j.h.req
	e := j.event(money.ToMinor(j.amount))
	e.IsDuplicate = func(o *orders.Info) bool { return o.Status == orders.StatusSettled } // a resent payout
	var prior int64
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		if bet, _ := sc.Flow.Orders().ByTransID(ctx, h.user, r.BetTxnId); bet != nil {
			prior = bet.BalanceNew
		}
		return callback.Fill{}, nil
	}
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.TransType, row.OrderID, row.ShoeID, row.Balance = "payout", itoa(r.RoundId), itoa(r.ShoeId), prior
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) { h.settled(ctx) }
	res, err := sc.Callback.Settle(ctx, e)
	if err == nil || errors.Is(err, callback.ErrLock) || errors.Is(err, callback.ErrNoPlayer) {
		return res, err
	}
	var be *wallet.BizError
	if errors.As(err, &be) && be.Code == wallet.Code_INVALID_ORDER_STATUS {
		// Already settled (the order list entry has expired): answer with the balance as it is.
		if b, berr := sc.Flow.BalanceOf(ctx, vlk.Code, h.user, r.Currency); berr == nil {
			return callback.Result{After: *b}, nil
		}
	}
	logx.WithContext(ctx).Errorf("%s payout failed: %v", h.tag(), err)
	sc.Flow.Orders().Failed(ctx, &orders.Info{IntTransId: sc.ID.String(), UserID: h.user, RoundID: itoa(r.RoundId), TransId: r.BetTxnId}, r, "SettleOrder failed: "+err.Error())
	return res, err
}

// ---- sweeper queues -------------------------------------------------------------------------------

// queueOpen puts a bet on the settle sweeper's queue, under the vendor's own user id as the legacy gateway did. A failed enqueue
// is only logged: the bet was placed.
func (h handler) queueOpen(ctx context.Context) {
	if err := h.sc.LuckoQueues.Fetch.Enqueue(ctx, h.req.UserId, h.req.BetTxnId); err != nil {
		logx.WithContext(ctx).Errorf("%s queueing the open bet failed: %v", h.tag(), err)
	}
}

// settled takes a paid bet off the settle queue and queues it for its valid bet.
func (h handler) settled(ctx context.Context) {
	if err := h.sc.LuckoQueues.Fetch.Dequeue(ctx, h.req.UserId, h.req.BetTxnId); err != nil {
		logx.WithContext(ctx).Errorf("%s taking the paid bet off the settle queue failed: %v", h.tag(), err)
	}
	if err := h.sc.LuckoQueues.Valid.Enqueue(ctx, h.req.UserId, h.req.BetTxnId); err != nil {
		logx.WithContext(ctx).Infof("%s queueing the valid bet failed (ignored): %v", h.tag(), err)
	}
}
