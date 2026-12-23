// Package predix holds the logic behind Predix's wallet callbacks: balance, bet, cancel, cashout, settle, batch_settle and
// batch_void. Every answer is HTTP 200 {code, message, ...}: 0 success, 1 member not found, 3 insufficient balance, 4 duplicate
// transaction, 5 invalid transaction, 99 failure. Amounts are decimal strings with 4 places, in the player's currency.
//
// Every call is signed: x-signature = HMAC-SHA256(security_key, METHOD + path + x-timestamp + x-nonce + body), the timestamp
// within 300s of our clock and the nonce used once. The account is "<prefix><our account>": the launch prefix, echoed back.
//
// A bet is an order under its transaction_id (all Predix orders are booked under one game key); cancel, cashout and settle name
// it by original_transaction_id. A settle on a bet that is already settled is a re-settle: the earlier payout is taken back and
// the order settled again with the running total (the amount of the call is an increment).
package predix

import (
	"context"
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
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vpx "oa.98ent.com/p9/game-connector/pkg/vendors/predix"

	"github.com/zeromicro/go-zero/core/logx"
)

type singleResp struct {
	Code                  int    `json:"code"`
	Message               string `json:"message"`
	Account               string `json:"account"`
	Currency              string `json:"currency"`
	Balance               string `json:"balance"`
	BalanceBefore         string `json:"balance_before,omitempty"`
	TransactionID         string `json:"transaction_id,omitempty"`
	ExternalTransactionID string `json:"external_transaction_id,omitempty"`
}

type batchItemResp struct {
	Code                  int    `json:"code"`
	TransactionID         string `json:"transaction_id"`
	Account               string `json:"account"`
	Currency              string `json:"currency"`
	Balance               string `json:"balance"`
	BalanceBefore         string `json:"balance_before,omitempty"`
	ExternalTransactionID string `json:"external_transaction_id,omitempty"`
}

type batchResp struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	BatchID string          `json:"batch_id"`
	Data    []batchItemResp `json:"data"`
}

// BadBody is what a body that is not JSON gets on a single-call route; BadBatchBody on a batch route.
var (
	BadBody      any = singleResp{Code: 99, Message: "invalid request"}
	BadBatchBody any = batchResp{Code: 99, Message: "invalid request"}
)

// fmtAmount is a balance with the 4 decimal places Predix wants.
func fmtAmount(v float64) string { return fmt.Sprintf("%.4f", v) }

// parseAmount reads a Predix decimal string (such as "100.0000").
func parseAmount(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

// call is one verified request.
type call struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	cfg vpx.Config
}

// start checks the signature of the call. A non-nil answer ends it.
func start(ctx context.Context, sc *svc.ServiceContext, denied any) (*call, any) {
	cfg, err := vendorcfg.Load[vpx.Config](ctx, sc.VendorCfg, vpx.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|predix] config unavailable, request refused: %v", err)
		return nil, denied
	}
	if !sc.PredixGuard.Verify(ctx, cfg.SecurityKey, "POST", vpx.PathFrom(ctx), vendorhttp.Header(ctx, "x-timestamp"), vendorhttp.Header(ctx, "x-nonce"),
		vendorhttp.Header(ctx, "x-signature"), vendorhttp.Body(ctx), time.Now()) {
		return nil, denied
	}
	return &call{ctx: ctx, sc: sc, f: sc.Flow, cfg: cfg}, nil
}

var (
	deniedSingle any = singleResp{Code: 99, Message: "signature verification failed"}
	deniedBatch  any = batchResp{Code: 99, Message: "signature verification failed"}
)

// locked runs fn under the player's wallet lock; ok=false means the lock could not be had.
func (c *call) locked(account string, fn func(ctx context.Context)) bool {
	err := c.f.WithUser(c.ctx, walletflow.ParseUsername(account), func(ctx context.Context) error {
		fn(ctx)
		return nil
	})
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[cb|predix|u=%s] lock failed: %v", account, err)
		return false
	}
	return true
}

// failed records a failed wallet call in the audit table only.
func (c *call) failed(account, roundID, transID string, req any, reason string) {
	c.f.Orders().Failed(c.ctx, &orders.Info{UserID: account, RoundID: roundID, TransId: transID, IntTransId: c.sc.ID.String(), CreateTime: time.Now()}, req, reason)
}

func (c *call) liveBalance(ctx context.Context, account, ccy string) string {
	if b, err := c.f.BalanceOf(ctx, vpx.Code, account, ccy); err == nil {
		return fmtAmount(b.Yuan)
	}
	return "0.0000"
}

// duplicate is the answer to a transaction_id seen before: code 4 with the balance of its first answer.
func duplicate(req *types.PredixSingleReq, o *orders.Info) singleResp {
	return singleResp{Code: 4, Message: "duplicate transaction", Account: req.Account, Currency: req.Currency, Balance: fmtAmount(money.ToYuan(o.BalanceNew))}
}

func (c *call) seen(ctx context.Context, account, txID string) *orders.Info {
	o, _ := c.f.Orders().ByTransID(ctx, account, txID)
	return o
}

// Balance answers the player's balance.
func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.PredixBalanceReq) any {
	c, deny := start(ctx, sc, deniedSingle)
	if deny != nil {
		return deny
	}
	account := c.cfg.RemovePrefix(req.Account)
	bal, err := c.f.BalanceOf(ctx, vpx.Code, account, req.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|predix|u=%s] balance failed: %v", account, err)
		return singleResp{Code: 1, Message: "member not found", Account: req.Account, Currency: req.Currency, Balance: "0.0000"}
	}
	return singleResp{Code: 0, Message: "success", Account: req.Account, Currency: req.Currency, Balance: fmtAmount(bal.Yuan)}
}

// refusal is an answer a hook gives instead of moving money.
type refusal struct{ r singleResp }

func (refusal) Error() string { return "refused" }

// event is what every single transaction shares; the caller adds its order key and hooks.
func event(account string, req *types.PredixSingleReq, amount float64) callback.Event {
	return callback.Event{Vendor: vpx.Code, Account: account, Key: req.TransactionId, RoundID: req.RoundId, GameKey: vpx.GameKey,
		Currency: req.Currency, Amount: money.ToMinor(amount), Request: req, FastDuplicate: true, FailRow: true}
}

// answer turns what the Processor returned into Predix's reply; failure is the reply when the wallet call itself failed.
func answer(err error, failure func() singleResp) singleResp {
	var rf refusal
	switch {
	case errors.As(err, &rf):
		return rf.r
	case errors.Is(err, callback.ErrLock):
		return singleResp{Code: 99, Message: "lock timeout"}
	}
	return failure()
}

// row is the audit row Predix keeps: the game id in game_id, no game key, and no balance before unless the caller sets one.
func row(r *orders.Info, req *types.PredixSingleReq) {
	r.GameID, r.GameKey, r.Balance = req.GameId, "", 0
}

// success is the reply of a transaction that moved money.
func success(req *types.PredixSingleReq, res callback.Result, before string) singleResp {
	return singleResp{
		Code: 0, Message: "success", Account: req.Account, Currency: req.Currency, Balance: fmtAmount(res.After.Yuan), BalanceBefore: before,
		TransactionID: req.TransactionId, ExternalTransactionID: res.Row.IntTransId,
	}
}

// Bet takes the stake.
func Bet(ctx context.Context, sc *svc.ServiceContext, req *types.PredixSingleReq) any {
	c, deny := start(ctx, sc, deniedSingle)
	if deny != nil {
		return deny
	}
	account := c.cfg.RemovePrefix(req.Account)
	bet := parseAmount(req.Amount)
	memberUnknown := singleResp{Code: 1, Message: "member not found", Account: req.Account, Currency: req.Currency, Balance: "0.0000"}
	var bal *walletflow.Balance
	e := event(account, req, bet)
	e.OrderKey, e.RoundNo = req.TransactionId, req.RoundId
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		var err error
		if bal, err = c.f.BalanceOf(ctx, vpx.Code, account, req.Currency); err != nil {
			return refusal{memberUnknown}
		}
		if bal.Yuan < bet {
			return refusal{singleResp{Code: 3, Message: "insufficient balance", Account: req.Account, Currency: req.Currency, Balance: fmtAmount(bal.Yuan)}}
		}
		return nil
	}
	e.Audit = func(r *orders.Info, _ callback.Result) { row(r, req); r.Balance = bal.Minor }
	e.Response = func(res callback.Result) any { return success(req, res, fmtAmount(bal.Yuan)) }
	res, err := sc.Callback.Bet(ctx, e)
	switch {
	case errors.Is(err, callback.ErrNoPlayer):
		return memberUnknown
	case err != nil:
		return answer(err, func() singleResp {
			return singleResp{Code: 99, Message: "bet failed", Account: req.Account, Currency: req.Currency, Balance: fmtAmount(bal.Yuan)}
		})
	case res.Duplicate:
		return duplicate(req, res.Row)
	}
	return res.Body
}

// Cancel refunds a cancelled bet.
func Cancel(ctx context.Context, sc *svc.ServiceContext, req *types.PredixSingleReq) any {
	c, deny := start(ctx, sc, deniedSingle)
	if deny != nil {
		return deny
	}
	account := c.cfg.RemovePrefix(req.Account)
	refund, zero := parseAmount(req.Amount), int64(0)
	var orig *orders.Info
	e := event(account, req, refund)
	e.OrderKey, e.Valid = req.OriginalTransactionId, &zero
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		orig = c.seen(ctx, account, req.OriginalTransactionId)
		return nil
	}
	e.Audit = func(r *orders.Info, _ callback.Result) { row(r, req) }
	e.Response = func(res callback.Result) any {
		before := ""
		if orig != nil {
			before = fmtAmount(money.ToYuan(orig.Balance))
		}
		return success(req, res, before)
	}
	res, err := sc.Callback.Cancel(ctx, e)
	switch {
	case err != nil:
		return answer(err, func() singleResp {
			return singleResp{Code: 5, Message: "invalid transaction", Account: req.Account, Currency: req.Currency, Balance: c.liveBalance(ctx, account, req.Currency)}
		})
	case res.Duplicate:
		return duplicate(req, res.Row)
	}
	return res.Body
}

// Cashout is an early settlement payout.
func Cashout(ctx context.Context, sc *svc.ServiceContext, req *types.PredixSingleReq) any {
	return doSettle(ctx, sc, req, "cashout")
}

// Settle is the final settlement. An amount of "0.0000" is a loss: the order closes with no payout.
func Settle(ctx context.Context, sc *svc.ServiceContext, req *types.PredixSingleReq) any {
	return doSettle(ctx, sc, req, "settle")
}

func invalidStatus(err error) bool { return errors.Is(err, wallet.ErrInvalidOrderStatus) }

func doSettle(ctx context.Context, sc *svc.ServiceContext, req *types.PredixSingleReq, settleType string) any {
	c, deny := start(ctx, sc, deniedSingle)
	if deny != nil {
		return deny
	}
	account := c.cfg.RemovePrefix(req.Account)
	payout := parseAmount(req.Amount)
	var betAmount int64
	balBefore := ""
	var latest *orders.Info
	confirm := settleType == "settle" || (settleType == "cashout" && req.TransactionType == "cashout_all")
	e := event(account, req, payout)
	e.OrderKey = req.OriginalTransactionId
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		if orig := c.seen(ctx, account, req.OriginalTransactionId); orig != nil {
			betAmount = orig.Amount
			balBefore = fmtAmount(money.ToYuan(orig.BalanceNew))
		}
		latest, _ = c.f.Orders().LastByOrderID(ctx, account, req.OriginalTransactionId)
		if latest != nil && latest.Status != orders.StatusSettled {
			latest = nil
		}
		return nil
	}
	// an order settled already is settled again: the payout so far is taken back and the sum is paid
	e.BeforeMoney = func(context.Context, callback.Event, walletflow.Balance) (callback.Fill, error) {
		if latest == nil {
			return callback.Fill{}, nil
		}
		rollback, cumulative := max(latest.Amount, 0), latest.Amount+e.Amount
		return callback.Fill{Undo: &rollback, Amount: &cumulative}, nil
	}
	if confirm {
		e.Valid = &betAmount
	}
	e.Audit = func(r *orders.Info, _ callback.Result) {
		row(r, req)
		if latest != nil {
			r.TransType = "resettle"
		} else {
			r.TransType = settleType
		}
	}
	e.Response = func(res callback.Result) any { return success(req, res, balBefore) }
	res, err := sc.Callback.Settle(ctx, e)
	switch {
	case err != nil:
		return answer(err, func() singleResp {
			msg := "settle failed"
			if latest != nil {
				msg = "resettle failed"
			}
			return singleResp{Code: 99, Message: msg, Account: req.Account, Currency: req.Currency, Balance: c.liveBalance(ctx, account, req.Currency)}
		})
	case res.Duplicate:
		return duplicate(req, res.Row)
	}
	return res.Body
}

// BatchSettle is the batch final settlement.
func BatchSettle(ctx context.Context, sc *svc.ServiceContext, req *types.PredixBatchSettleReq) any {
	c, deny := start(ctx, sc, deniedBatch)
	if deny != nil {
		return deny
	}
	items := make([]batchItemResp, 0, len(req.Items))
	for _, item := range req.Items {
		items = append(items, c.batchSettle(item))
	}
	return batchResp{Code: 0, Message: "success", BatchID: req.BatchId, Data: items}
}

func (c *call) batchSettle(item types.PredixBatchItem) batchItemResp {
	account := c.cfg.RemovePrefix(item.Account)
	payout := parseAmount(item.Amount)
	itemDup := func(o *orders.Info) batchItemResp {
		return batchItemResp{Code: 4, TransactionID: item.TransactionId, Account: item.Account, Currency: item.Currency, Balance: fmtAmount(money.ToYuan(o.BalanceNew))}
	}
	itemFail := batchItemResp{Code: 99, TransactionID: item.TransactionId, Account: item.Account, Currency: item.Currency, Balance: "0.0000"}
	if o := c.seen(c.ctx, account, item.TransactionId); o != nil {
		return itemDup(o)
	}
	betAmount := 0.0
	balBefore := ""
	if orig := c.seen(c.ctx, account, item.OriginalTransactionId); orig != nil {
		betAmount = money.ToYuan(orig.Amount)
		balBefore = fmtAmount(money.ToYuan(orig.BalanceNew))
	}
	out := itemFail
	c.locked(account, func(ctx context.Context) {
		l := logx.WithContext(ctx)
		if o := c.seen(ctx, account, item.TransactionId); o != nil {
			out = itemDup(o)
			return
		}
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vpx.Code, Username: account, GameKey: vpx.GameKey, OrderKey: item.OriginalTransactionId, Currency: item.Currency, Payout: payout})
		if err != nil {
			l.Errorf("[cb|predix|u=%s|k=%s] batch settle failed tx=%s: %v", account, item.TransactionId, item.TransactionId, err)
			c.failed(account, item.RoundId, item.TransactionId, item, "SettleOrder failed: "+err.Error())
			return
		}
		if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vpx.Code, Username: account, GameKey: vpx.GameKey, OrderKey: item.OriginalTransactionId, Valid: betAmount}); err != nil {
			l.Infof("[cb|predix|u=%s|k=%s] batch settle confirm valid failed tx=%s (ignored): %v", account, item.TransactionId, item.TransactionId, err)
		}
		sfid := c.sc.ID.String()
		resp := batchItemResp{
			Code: 0, TransactionID: item.TransactionId, Account: item.Account, Currency: item.Currency, Balance: fmtAmount(settled.Yuan), BalanceBefore: balBefore,
			ExternalTransactionID: sfid,
		}
		now := time.Now()
		c.f.Orders().Save(ctx, &orders.Info{
			TransId: item.TransactionId, OrderID: item.OriginalTransactionId, UserID: account, RoundID: item.RoundId, GameID: item.GameId, Amount: money.ToMinor(payout),
			Currency: item.Currency, TransType: "settle", BalanceNew: settled.Minor, IntTransId: sfid, WalletLogId: strconv.FormatInt(settled.OrderID, 10),
			Status: orders.StatusSettled, CreateTime: now, UpdateTime: now,
		}, item, resp, "")
		out = resp
	})
	return out
}

// BatchVoid is the batch void: transaction_type "void" refunds an unsettled bet, "void_resettle" reverses a settled one.
func BatchVoid(ctx context.Context, sc *svc.ServiceContext, req *types.PredixBatchVoidReq) any {
	c, deny := start(ctx, sc, deniedBatch)
	if deny != nil {
		return deny
	}
	items := make([]batchItemResp, 0, len(req.Items))
	for _, item := range req.Items {
		items = append(items, c.batchVoid(item))
	}
	return batchResp{Code: 0, Message: "success", BatchID: req.BatchId, Data: items}
}

func (c *call) batchVoid(item types.PredixBatchVoidItem) batchItemResp {
	account := c.cfg.RemovePrefix(item.Account)
	refund := parseAmount(item.Amount)
	itemDup := func(o *orders.Info) batchItemResp {
		return batchItemResp{Code: 4, TransactionID: item.TransactionId, Account: item.Account, Currency: item.Currency, Balance: fmtAmount(money.ToYuan(o.BalanceNew))}
	}
	itemFail := batchItemResp{Code: 99, TransactionID: item.TransactionId, Account: item.Account, Currency: item.Currency, Balance: "0.0000"}
	if o := c.seen(c.ctx, account, item.TransactionId); o != nil {
		return itemDup(o)
	}
	// the original bet gives the balance before the void
	balBefore := ""
	if orig := c.seen(c.ctx, account, item.OriginalTransactionId); orig != nil {
		balBefore = fmtAmount(money.ToYuan(orig.BalanceNew))
	}
	// the latest record of the bet tells settled from unsettled, and a win from a loss
	latest, _ := c.f.Orders().LastByOrderID(c.ctx, account, item.OriginalTransactionId)
	isSettled := latest != nil && latest.Status == orders.StatusSettled
	isWin := isSettled && latest.Amount > 0
	out := itemFail
	c.locked(account, func(ctx context.Context) {
		l := logx.WithContext(ctx)
		if o := c.seen(ctx, account, item.TransactionId); o != nil {
			out = itemDup(o)
			return
		}
		// settled with a win: the payout is rolled back before the cancel
		if isSettled && isWin {
			if _, err := c.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vpx.Code, Username: account, GameKey: vpx.GameKey, OrderKey: item.OriginalTransactionId, Currency: item.Currency, Amount: money.ToYuan(latest.Amount)}); err != nil {
				l.Errorf("[cb|predix|u=%s|k=%s] batch void rollback failed tx=%s type=%s: %v", account, item.TransactionId, item.TransactionId, item.TransactionType, err)
				c.failed(account, item.RoundId, item.TransactionId, item, "RollbackOrder failed: "+err.Error())
				return
			}
		}
		cancelled, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vpx.Code, Username: account, GameKey: vpx.GameKey, OrderKey: item.OriginalTransactionId, Currency: item.Currency, Refund: refund})
		if err != nil {
			l.Errorf("[cb|predix|u=%s|k=%s] batch void cancel failed tx=%s type=%s: %v", account, item.TransactionId, item.TransactionId, item.TransactionType, err)
			c.failed(account, item.RoundId, item.TransactionId, item, "CancelOrder failed: "+err.Error())
			return
		}
		if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vpx.Code, Username: account, GameKey: vpx.GameKey, OrderKey: item.OriginalTransactionId, Valid: 0}); err != nil {
			l.Infof("[cb|predix|u=%s|k=%s] batch void confirm valid failed tx=%s (ignored): %v", account, item.TransactionId, item.TransactionId, err)
		}
		transType := item.TransactionType
		if transType == "" {
			transType = "void"
		}
		sfid := c.sc.ID.String()
		resp := batchItemResp{
			Code: 0, TransactionID: item.TransactionId, Account: item.Account, Currency: item.Currency, Balance: fmtAmount(cancelled.Yuan), BalanceBefore: balBefore,
			ExternalTransactionID: sfid,
		}
		now := time.Now()
		c.f.Orders().Save(ctx, &orders.Info{
			TransId: item.TransactionId, OrderID: item.OriginalTransactionId, UserID: account, RoundID: item.RoundId, GameID: item.GameId, Amount: money.ToMinor(refund),
			Currency: item.Currency, TransType: transType, BalanceNew: cancelled.Minor, IntTransId: sfid, WalletLogId: strconv.FormatInt(cancelled.OrderID, 10),
			Status: orders.StatusCancelled, CreateTime: now, UpdateTime: now,
		}, item, resp, "")
		out = resp
	})
	return out
}
