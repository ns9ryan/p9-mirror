// Package via holds the logic behind ViA's wallet callbacks: GET /balance/player and POST /v2/balance/change.
//
// A transaction is identified by its transactionId: the order list keeps one record per transaction under it, and a
// call that comes again gets the balance that first answer left. A bet is the order named by the call's orderId; its
// settle, cancel and resettle name the same orderId. Every answer is JSON {code, data, message, serverTime}: HTTP 200
// with code 0, or HTTP 400 with an error code.
package via

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vvia "oa.98ent.com/p9/game-connector/pkg/vendors/via"

	"github.com/zeromicro/go-zero/core/logx"
)

// ViA error codes used here.
const (
	codePlayerNotFound     = 1005
	codeTransactionRecord  = 1004
	codeChangeStatusFailed = 1006
	codeInsufficient       = 1011
	codeUpdateFailed       = 1016
	codeGetBalanceFailed   = 1029
)

var errInsufficient = errors.New("via: insufficient balance")

type rsp struct {
	Code       int    `json:"code"`
	Data       any    `json:"data,omitempty"`
	Message    string `json:"message"`
	ServerTime int64  `json:"serverTime"`
}

func ok(data any) any {
	return rsp{Code: 0, Data: data, Message: "SUCCESS", ServerTime: time.Now().UnixMilli()}
}

func fail(code int, msg string) any {
	return vendorhttp.Status{Code: http.StatusBadRequest, Body: rsp{Code: code, Message: msg, ServerTime: time.Now().UnixMilli()}}
}

// BadBody is what a request that cannot be read gets.
var BadBody = fail(codeTransactionRecord, "交易紀錄產生失敗")

type balanceData struct {
	VendorPlayerId  string  `json:"vendorPlayerId"`
	Balance         float64 `json:"balance"`
	TransactionTime int64   `json:"transactionTime"`
}

type changeData struct {
	Balance         float64 `json:"balance"`
	TransactionTime int64   `json:"transactionTime"`
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

type changeReq struct {
	OrderType           string  `json:"orderType"` // TIP, BET or BONUS
	VendorPlayerId      string  `json:"vendorPlayerId"`
	TransactionId       string  `json:"transactionId"`
	OrderId             string  `json:"orderId"`
	TransactionAmount   float64 `json:"transactionAmount"` // signed: positive credits the player
	TransactionBehavior string  `json:"transactionBehavior"`
	TipOrder            struct {
		GameCode string `json:"gameCode"`
	} `json:"tipOrder"`
	BetOrder struct {
		GameCode string  `json:"gameCode"`
		Bet      float64 `json:"bet"`
		ValidBet float64 `json:"validBet"`
		DrawId   string  `json:"drawId"`
	} `json:"betOrder"`
	BonusOrder struct {
		BonusOrderId string `json:"bonusOrderId"`
	} `json:"bonusOrder"`
}

// ccy is the currency of ViA's orders: the first the vendor config lists.
func ccy(ctx context.Context, sc *svc.ServiceContext) string {
	cfg, err := vendorcfg.Load[struct {
		Currency string `json:"currency"`
	}](ctx, sc.VendorCfg, vvia.Code)
	if err == nil {
		if l := currency.ParseList(cfg.Currency); len(l) > 0 {
			return l[0]
		}
	}
	return vvia.FallbackCurrency
}

// ---- balance --------------------------------------------------------------------------------------

func Balance(ctx context.Context, sc *svc.ServiceContext, _ *types.ViaBalanceReq) any {
	account := vendorhttp.Query(ctx, "vendorPlayerId")
	if account == "" {
		return fail(codePlayerNotFound, "找不到玩家")
	}
	b, err := sc.Flow.BalanceOf(ctx, vvia.Code, account, ccy(ctx, sc))
	if err != nil || b.Code != int32(wallet.Code_SUCCESS) {
		logx.WithContext(ctx).Errorf("[cb|via|u=%s] balance failed: %v", account, err)
		return fail(codeGetBalanceFailed, "取得玩家餘額失敗")
	}
	return ok(balanceData{VendorPlayerId: account, Balance: round4(b.Yuan), TransactionTime: time.Now().UnixMilli()})
}

// refused is an answer given before any money moves: an unreadable body or no player.
type refused struct{ r any }

func (*refused) Error() string { return "via: refused" }

// job is a balance change after the checks: the request and the currency the vendor is configured for.
type job struct {
	r   *changeReq
	ccy string
}

// Wallet is ViA's side of a money callback (handler/callback.Vendor): the body check and the replies.
type Wallet struct{}

func (Wallet) Open(ctx context.Context, sc *svc.ServiceContext, _ *types.ViaChangeReq) (*job, error) {
	var req changeReq
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		return nil, &refused{BadBody}
	}
	if req.VendorPlayerId == "" || req.TransactionId == "" {
		return nil, &refused{fail(codePlayerNotFound, "找不到玩家")}
	}
	return &job{r: &req, ccy: ccy(ctx, sc)}, nil
}

func (Wallet) Reply(_ context.Context, _ *job, res callback.Result, err error) any {
	var ref *refused
	switch {
	case errors.As(err, &ref):
		return ref.r
	case errors.Is(err, callback.ErrLock):
		return fail(codeChangeStatusFailed, "變更狀態失敗")
	case errors.Is(err, errInsufficient):
		return fail(codeInsufficient, "玩家餘額不足")
	case err != nil:
		return fail(codeUpdateFailed, "更新玩家餘額失敗")
	case res.Duplicate: // a resend gets the balance its first answer left
		return ok(changeData{Balance: round4(money.ToYuan(res.Row.BalanceNew)), TransactionTime: time.Now().UnixMilli()})
	}
	return ok(changeData{Balance: round4(res.After.Yuan), TransactionTime: time.Now().UnixMilli()})
}

// BalanceChange does what the order type and behavior ask. Every failure is kept as an audit-only row, with the reason as the
// wallet (or the check) gave it.
func BalanceChange(ctx context.Context, sc *svc.ServiceContext, j *job) (callback.Result, error) {
	res, err := dispatch(ctx, sc, j)
	if err != nil && !errors.Is(err, callback.ErrLock) {
		r := j.r
		logx.WithContext(ctx).Errorf("[cb|via|u=%s|k=%s] %s/%s failed: %v", r.VendorPlayerId, r.TransactionId, r.OrderType, r.TransactionBehavior, err)
		sc.Flow.Orders().Failed(ctx, &orders.Info{IntTransId: sc.ID.String(), UserID: r.VendorPlayerId, RoundID: r.BetOrder.DrawId, TransId: r.TransactionId}, r, callback.Reason(err))
	}
	return res, err
}

// event is what every behavior has in common: the transaction is the duplicate check, the order id the wallet order.
func (j *job) event(game, round string, amount int64) callback.Event {
	r := j.r
	return callback.Event{
		Vendor: vvia.Code, Account: r.VendorPlayerId, Key: r.TransactionId, OrderKey: r.OrderId, RoundID: round, RoundNo: round, GameKey: game,
		Currency: j.ccy, Amount: amount, Request: r,
	}
}

// shape is how ViA's rows differ from the default: the request's order id, the game as GameID only, the signed amount, no
// balance before. A status of 0 keeps the operation's.
func (j *job) shape(transType, game, round string, amount int64, status int) func(*orders.Info, callback.Result) {
	return func(row *orders.Info, _ callback.Result) {
		row.TransType, row.OrderID, row.RoundID, row.GameID, row.GameKey, row.Amount, row.Balance = transType, j.r.OrderId, round, game, "", amount, 0
		if status != 0 {
			row.Status = status
		}
	}
}

// refuse is a call that fails after the lock and the duplicate check, as the legacy gateway did.
func refuse(ctx context.Context, sc *svc.ServiceContext, e callback.Event, err error) (callback.Result, error) {
	return sc.Callback.Run(ctx, e, func(context.Context, *callback.Tx) (callback.Result, error) { return callback.Result{}, err })
}

func dispatch(ctx context.Context, sc *svc.ServiceContext, j *job) (callback.Result, error) {
	r := j.r
	switch r.OrderType {
	case "BET":
		return betOrder(ctx, sc, j)
	case "TIP":
		amount := money.ToMinor(-math.Abs(r.TransactionAmount))
		e := j.event(r.TipOrder.GameCode, r.OrderId, amount)
		e.OrderKey, e.Audit = r.TransactionId, j.shape("tip", r.TipOrder.GameCode, r.OrderId, amount, 0)
		return sc.Callback.Direct(ctx, e)
	case "BONUS":
		e := j.event("", "", 0)
		return sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
			cfg, err := vendorcfg.Load[vvia.Config](ctx, sc.VendorCfg, vvia.Code)
			if err != nil || cfg.BonusGameKey == "" {
				return callback.Result{}, errors.New("bonus_game_key is not configured")
			}
			round, amount := r.BonusOrder.BonusOrderId, money.ToMinor(math.Abs(r.TransactionAmount))
			d := j.event(cfg.BonusGameKey, round, amount)
			d.OrderKey, d.Audit = r.TransactionId, j.shape("bonus", "", round, amount, 0)
			return tx.Direct(ctx, d)
		})
	}
	return refuse(ctx, sc, j.event("", "", 0), fmt.Errorf("unknown orderType %q", r.OrderType))
}

func betOrder(ctx context.Context, sc *svc.ServiceContext, j *job) (callback.Result, error) {
	r, f := j.r, sc.Flow
	bo, account, game, round := r.BetOrder, r.VendorPlayerId, r.BetOrder.GameCode, r.BetOrder.DrawId
	signed := money.ToMinor(r.TransactionAmount)
	switch r.TransactionBehavior {
	case "BET":
		stake := math.Abs(r.TransactionAmount)
		e := j.event(game, round, money.ToMinor(stake))
		e.Audit = j.shape("bet", game, round, signed, 0)
		e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
			before, err := f.BalanceOf(ctx, vvia.Code, account, j.ccy)
			if err != nil || before.Code != int32(wallet.Code_SUCCESS) {
				return callback.Fill{}, fmt.Errorf("check balance: %v", err)
			}
			if before.Yuan < stake {
				return callback.Fill{}, errInsufficient
			}
			return callback.Fill{}, nil
		}
		return sc.Callback.Bet(ctx, e)

	case "SETTLE":
		e := j.event(game, round, signed)
		valid := money.ToMinor(bo.ValidBet)
		e.Valid, e.ValidCap, e.Audit = &valid, money.ToMinor(bo.Bet), j.shape("settle", game, round, signed, 0)
		return sc.Callback.Settle(ctx, e)

	case "VOID_CANCEL":
		if r.TransactionAmount >= 0 {
			e := j.event(game, round, signed)
			none := int64(0)
			e.Valid, e.Audit = &none, j.shape("cancel", game, round, signed, 0)
			return sc.Callback.Cancel(ctx, e)
		}
		e := j.event(game, round, 0)
		e.Audit = j.shape("resettle", game, round, signed, orders.StatusCancelled)
		return sc.Callback.Resettle(ctx, e)

	case "RESETTLE":
		return sc.Callback.Run(ctx, j.event(game, round, 0), func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
			prev := 0.0
			if o, _ := f.Orders().LastByOrderID(ctx, account, r.OrderId); o != nil {
				prev = money.ToYuan(o.Amount)
			}
			total := prev + r.TransactionAmount
			if _, err := f.Rollback(ctx, walletflow.RollbackIn{VenCode: vvia.Code, Username: account, GameKey: game, OrderKey: r.OrderId, Currency: j.ccy, Amount: prev}); err != nil && !isInvalidStatus(err) {
				return callback.Result{}, fmt.Errorf("resettle rollback: %w", err)
			}
			s := j.event(game, round, money.ToMinor(total))
			valid := money.ToMinor(bo.ValidBet)
			s.Valid, s.ValidCap, s.Audit = &valid, money.ToMinor(bo.Bet), j.shape("resettle", game, round, money.ToMinor(total), 0)
			return tx.Settle(ctx, s)
		})

	case "CANCELLED":
		return sc.Callback.Run(ctx, j.event(game, round, 0), func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
			open, _ := f.Orders().LastByOrderID(ctx, account, r.OrderId)
			if open == nil || open.Status != orders.StatusOpen { // nothing to cancel: answer with the balance as it is
				b, err := f.BalanceOf(ctx, vvia.Code, account, j.ccy)
				if err != nil {
					return callback.Result{}, nil
				}
				return callback.Result{After: *b}, nil
			}
			if round == "" {
				round = open.RoundID
			}
			if game == "" {
				game = open.GameKey
			}
			amount := open.Amount
			if amount < 0 {
				amount = -amount
			}
			c := j.event(game, round, amount)
			c.Audit = j.shape("cancel", game, round, 0, 0)
			return tx.Cancel(ctx, c)
		})
	}
	return refuse(ctx, sc, j.event(game, round, 0), fmt.Errorf("unknown transactionBehavior %q for orderType BET", r.TransactionBehavior))
}

func isInvalidStatus(err error) bool {
	var be *wallet.BizError
	return errors.As(err, &be) && be.Code == wallet.Code_INVALID_ORDER_STATUS
}
