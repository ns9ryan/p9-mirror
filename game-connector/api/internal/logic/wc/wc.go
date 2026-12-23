// Package wc holds the logic behind WHITECLIFF's wallet callbacks: balance, debit, credit, bonus and resettle. Every answer is
// HTTP 200 {status, balance, error}: status 1 is success, 0 a failure with an error code. Every call carries the shared secret
// in the secret-key header.
//
// A debit opens an order under its txn_id (and, when it carries credit_amount, settles it at once, for providers that send bet
// and result together). The credit settles that order, or cancels it when is_cancel is 1, and is recorded as "credit_<txn_id>".
// A bonus is a zero-stake order settled for the amount ("bonus_<txn_id>"). A resettle (sportsbook) corrects a payout
// ("resettle_<txn_id>").
//
// Not on the shared callback Processor on purpose: a debit with credit_amount writes the settle's audit row first and then
// the bet row carrying the settled balance, a credit settles even when no bet was booked, and the valid bet of the live
// product goes to a queue instead of the wallet. handler/wc/testdata/golden.txt pins all of it.
package wc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vwc "oa.98ent.com/p9/game-connector/pkg/vendors/wc"

	"github.com/zeromicro/go-zero/core/logx"
)

// The error codes WHITECLIFF understands.
const (
	errAccessDenied      = "ACCESS_DENIED"
	errInvalidUser       = "INVALID_USER"
	errDuplicateDebit    = "DUPLICATE_DEBIT"
	errDuplicateCredit   = "DUPLICATE_CREDIT"
	errDuplicateBonus    = "DUPLICATE_BONUS"
	errInsufficientFunds = "INSUFFICIENT_FUNDS"
	errInvalidDebit      = "INVALID_DEBIT"
	errInvalidCredit     = "INVALID_CREDIT"
	errUnknown           = "UNKNOWN_ERROR"
)

type response struct {
	Status  int     `json:"status"`
	Balance float64 `json:"balance,omitempty"`
	Error   string  `json:"error,omitempty"`
}

func okResp(bal float64) response  { return response{Status: 1, Balance: bal} }
func errResp(code string) response { return response{Status: 0, Error: code} }

// BadBody is what a body that is not JSON gets.
var BadBody any = errResp(errUnknown)

// debitReq is the body of POST /debit.
type debitReq struct {
	UserID       int64    `json:"user_id"`
	Amount       float64  `json:"amount"`
	PrdID        int      `json:"prd_id"`
	TxnID        string   `json:"txn_id"`
	RoundID      string   `json:"round_id"`
	GameID       int      `json:"game_id"`
	CreditAmount *float64 `json:"credit_amount,omitempty"` // present for providers that send bet and result together
	DebitTime    string   `json:"debit_time"`
	Sid          string   `json:"sid"`
}

// creditReq is the body of POST /credit.
type creditReq struct {
	UserID     int64   `json:"user_id"`
	Amount     float64 `json:"amount"`
	PrdID      int     `json:"prd_id"`
	TxnID      string  `json:"txn_id"`
	RoundID    string  `json:"round_id"`
	IsCancel   int     `json:"is_cancel"` // 0 a win, 1 a cancel or refund
	CreditTime string  `json:"credit_time"`
	GameID     int     `json:"game_id"`
	Sid        string  `json:"sid"`
}

// bonusReq is the body of POST /bonus.
type bonusReq struct {
	UserID     int64   `json:"user_id"`
	Type       int     `json:"type"` // 0 in-game bonus, 1 promotion, 2 jackpot
	Amount     float64 `json:"amount"`
	PrdID      int     `json:"prd_id"`
	TxnID      string  `json:"txn_id"`
	GameID     int     `json:"game_id"`
	Sid        string  `json:"sid"`
	RoundID    string  `json:"round_id"`
	BonusTime  string  `json:"bonus_time"`
	FreespinID string  `json:"freespin_id,omitempty"`
	IsEndRound bool    `json:"is_endround,omitempty"`
}

// resettleReq is the body of POST /resettle (sportsbook only).
type resettleReq struct {
	UserID           int64   `json:"user_id"`
	Amount           float64 `json:"amount"`
	PrdID            int     `json:"prd_id"`
	TxnID            string  `json:"txn_id"`
	IsCancel         int     `json:"is_cancel"`
	ResettlementTime string  `json:"resettlement_time"`
	Sid              string  `json:"sid"`
}

// balanceReq is the body of POST /balance.
type balanceReq struct {
	UserID int64  `json:"user_id"`
	PrdID  int    `json:"prd_id"`
	Sid    string `json:"sid"`
}

// call is one verified request.
type call struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
}

// start checks the secret-key header and decodes the raw body into dst. A non-nil answer ends the call.
func start(ctx context.Context, sc *svc.ServiceContext, dst any) (*call, any) {
	cfg, err := vendorcfg.Load[vwc.Config](ctx, sc.VendorCfg, vwc.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|wc] config unavailable, request refused: %v", err)
		return nil, errResp(errAccessDenied)
	}
	if !cfg.SecretOK(vendorhttp.Header(ctx, "secret-key")) {
		return nil, errResp(errAccessDenied)
	}
	if err := json.Unmarshal(vendorhttp.Body(ctx), dst); err != nil {
		return nil, errResp(errUnknown)
	}
	return &call{ctx: ctx, sc: sc, f: sc.Flow}, nil
}

// locked runs fn under the player's wallet lock.
func (c *call) locked(account string, fn func(ctx context.Context) response) response {
	var out response
	err := c.f.WithUser(c.ctx, walletflow.ParseUsername(account), func(ctx context.Context) error {
		out = fn(ctx)
		return nil
	})
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[cb|wc|u=%s] lock failed: %v", account, err)
		return errResp(errUnknown)
	}
	return out
}

// failed records a failed wallet call in the audit table only.
func (c *call) failed(account, roundID, transID string, req any, reason string) {
	c.f.Orders().Failed(c.ctx, &orders.Info{UserID: account, RoundID: roundID, TransId: transID, IntTransId: c.sc.ID.String(), CreateTime: time.Now()}, req, reason)
}

func (c *call) exists(ctx context.Context, account, transID string) bool {
	o, _ := c.f.Orders().ByTransID(ctx, account, transID)
	return o != nil
}

func gameKey(prdID, gameID int) string { return fmt.Sprintf("%d-%d", prdID, gameID) }

// Balance answers the player's balance.
func Balance(ctx context.Context, sc *svc.ServiceContext, _ *types.WcReq) any {
	var req balanceReq
	c, deny := start(ctx, sc, &req)
	if deny != nil {
		return deny
	}
	account := sc.WCUsers.LoginName(ctx, req.UserID)
	bal, err := c.f.BalanceOf(ctx, vwc.Code, account, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|wc|u=%s] balance failed uid=%d: %v", account, req.UserID, err)
		return errResp(errInvalidUser)
	}
	return okResp(bal.Yuan)
}

// Debit takes the stake. With credit_amount it settles the round at once.
func Debit(ctx context.Context, sc *svc.ServiceContext, _ *types.WcReq) any {
	var req debitReq
	c, deny := start(ctx, sc, &req)
	if deny != nil {
		return deny
	}
	account := sc.WCUsers.LoginName(ctx, req.UserID)
	game := gameKey(req.PrdID, req.GameID)
	if c.exists(ctx, account, req.TxnID) {
		return errResp(errDuplicateDebit)
	}
	// the balance is checked before the lock is taken
	bal, err := c.f.BalanceOf(ctx, vwc.Code, account, "")
	if err != nil {
		return errResp(errInvalidUser)
	}
	if bal.Yuan < req.Amount {
		return errResp(errInsufficientFunds)
	}
	return c.locked(account, func(ctx context.Context) response {
		l := logx.WithContext(ctx)
		tag := "[cb|wc|u=" + account + "|k=" + req.TxnID + "]"
		if c.exists(ctx, account, req.TxnID) {
			return errResp(errDuplicateDebit)
		}
		created, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vwc.Code, Username: account, GameKey: game, OrderKey: req.TxnID, RoundNo: req.RoundID, Amount: req.Amount})
		if err != nil {
			l.Errorf("%s debit create order failed: %v", tag, err)
			c.failed(account, req.RoundID, req.TxnID, req, "CreateOrder failed: "+err.Error())
			return errResp(errUnknown)
		}
		sfid := sc.ID.String()
		after := created.Yuan
		now := time.Now()
		// Providers that send bet and result together put credit_amount in the debit, which settles the round at once.
		if req.CreditAmount != nil {
			credit := *req.CreditAmount
			settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vwc.Code, Username: account, GameKey: game, OrderKey: req.TxnID, Payout: credit})
			if err != nil {
				l.Errorf("%s debit inline settle failed: %v", tag, err)
			} else {
				after = settled.Yuan
				// the inline credit is recorded under its own key, so a credit call that follows is a repeat
				c.f.Orders().Save(ctx, &orders.Info{
					TransId: "credit_" + req.TxnID, OrderID: req.TxnID, UserID: account, RoundID: req.RoundID, GameID: game, Amount: money.ToMinor(credit),
					Currency: bal.Currency, TransType: "settle", BalanceNew: settled.Minor, IntTransId: sfid,
					WalletLogId: strconv.FormatInt(settled.OrderID, 10), Status: orders.StatusSettled, CreateTime: now, UpdateTime: now,
				}, req, okResp(after), "")
				c.confirmValid(ctx, tag, req.PrdID, account, game, req.TxnID, req.Amount)
			}
		} else if sc.WCQueues.Settle != nil {
			// an open bet: queued for the settle sweeper, in case the credit never comes
			if err := sc.WCQueues.Settle.Enqueue(ctx, account, req.TxnID); err != nil {
				l.Infof("%s debit pending enqueue failed txn=%s: %v", tag, req.TxnID, err)
			}
		}
		c.f.Orders().Save(ctx, &orders.Info{
			TransId: req.TxnID, OrderID: req.TxnID, UserID: account, RoundID: req.RoundID, GameID: game, Amount: money.ToMinor(req.Amount),
			Currency: bal.Currency, TransType: "bet", Balance: bal.Minor, BalanceNew: money.ToMinor(after), IntTransId: sfid,
			WalletLogId: strconv.FormatInt(created.OrderID, 10), Status: orders.StatusOpen, CreateTime: now, UpdateTime: now,
		}, req, okResp(after), "")
		return okResp(after)
	})
}

// confirmValid records the valid bet of a settled order. The Evolution live product (prd 1) is the only one whose valid bet comes
// from WHITECLIFF's getRawData report, so it is queued for the valid-bet sweeper instead; the others confirm the stake at once.
func (c *call) confirmValid(ctx context.Context, tag string, prdID int, account, game, orderKey string, valid float64) {
	if vwc.IsLiveProduct(prdID) {
		if c.sc.WCQueues.Valid != nil {
			if err := c.sc.WCQueues.Valid.Enqueue(ctx, account, orderKey); err != nil {
				logx.WithContext(ctx).Infof("%s valid bet enqueue failed txn=%s: %v", tag, orderKey, err)
			}
		}
		return
	}
	if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vwc.Code, Username: account, GameKey: game, OrderKey: orderKey, Valid: valid}); err != nil {
		logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", tag, err)
	}
}

// Credit settles a round, or cancels it when is_cancel is 1.
func Credit(ctx context.Context, sc *svc.ServiceContext, _ *types.WcReq) any {
	var req creditReq
	c, deny := start(ctx, sc, &req)
	if deny != nil {
		return deny
	}
	account := sc.WCUsers.LoginName(ctx, req.UserID)
	game := gameKey(req.PrdID, req.GameID)
	creditKey := "credit_" + req.TxnID
	if c.exists(ctx, account, creditKey) {
		return errResp(errDuplicateCredit)
	}
	// the player must exist before a settle or cancel is tried
	if _, err := c.f.BalanceOf(ctx, vwc.Code, account, ""); err != nil {
		logx.WithContext(ctx).Errorf("[cb|wc|u=%s] credit balance failed uid=%d: %v", account, req.UserID, err)
		return errResp(errInvalidUser)
	}
	// the original debit gives the bet amount
	betAmount := 0.0
	if orig, _ := c.f.Orders().ByTransID(ctx, account, req.TxnID); orig != nil {
		betAmount = money.ToYuan(orig.Amount)
	}
	return c.locked(account, func(ctx context.Context) response {
		l := logx.WithContext(ctx)
		tag := "[cb|wc|u=" + account + "|k=" + req.TxnID + "]"
		if c.exists(ctx, account, creditKey) {
			return errResp(errDuplicateCredit)
		}
		sfid := sc.ID.String()
		now := time.Now()
		if req.IsCancel == 1 {
			cancelled, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vwc.Code, Username: account, GameKey: game, OrderKey: req.TxnID, Refund: betAmount})
			if err != nil {
				l.Errorf("%s credit cancel failed: %v", tag, err)
				c.failed(account, req.RoundID, creditKey, req, "CancelOrder failed: "+err.Error())
				return errResp(errInvalidDebit)
			}
			resp := okResp(cancelled.Yuan)
			c.f.Orders().Save(ctx, &orders.Info{
				TransId: creditKey, OrderID: req.TxnID, UserID: account, RoundID: req.RoundID, GameID: game, Amount: money.ToMinor(betAmount),
				TransType: "cancel", BalanceNew: cancelled.Minor, IntTransId: sfid, WalletLogId: strconv.FormatInt(cancelled.OrderID, 10),
				Status: orders.StatusCancelled, CreateTime: now, UpdateTime: now,
			}, req, resp, "")
			return resp
		}
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vwc.Code, Username: account, GameKey: game, OrderKey: req.TxnID, Payout: req.Amount})
		if err != nil {
			// a race with a sweeper that settled the order already: answered as done
			if errors.Is(err, wallet.ErrInvalidOrderStatus) {
				if cached, _ := c.f.Orders().ByTransID(ctx, account, creditKey); cached != nil && cached.BalanceNew > 0 {
					return okResp(money.ToYuan(cached.BalanceNew))
				}
				bal, berr := c.f.BalanceOf(ctx, vwc.Code, account, "")
				if berr != nil {
					l.Errorf("%s credit idempotent balance failed: %v", tag, berr)
					return errResp(errInvalidDebit)
				}
				return okResp(bal.Yuan)
			}
			l.Errorf("%s credit settle failed: %v", tag, err)
			c.failed(account, req.RoundID, creditKey, req, "SettleOrder failed: "+err.Error())
			return errResp(errInvalidDebit)
		}
		resp := okResp(settled.Yuan)
		c.f.Orders().Save(ctx, &orders.Info{
			TransId: creditKey, OrderID: req.TxnID, UserID: account, RoundID: req.RoundID, GameID: game, Amount: money.ToMinor(req.Amount),
			TransType: "settle", BalanceNew: settled.Minor, IntTransId: sfid, WalletLogId: strconv.FormatInt(settled.OrderID, 10),
			Status: orders.StatusSettled, CreateTime: now, UpdateTime: now,
		}, req, resp, "")
		c.confirmValid(ctx, tag, req.PrdID, account, game, req.TxnID, betAmount)
		return resp
	})
}

// Bonus credits a bonus to the player: a zero-stake order settled for the amount.
func Bonus(ctx context.Context, sc *svc.ServiceContext, _ *types.WcReq) any {
	var req bonusReq
	c, deny := start(ctx, sc, &req)
	if deny != nil {
		return deny
	}
	account := sc.WCUsers.LoginName(ctx, req.UserID)
	game := gameKey(req.PrdID, req.GameID)
	bonusKey := "bonus_" + req.TxnID
	roundID := req.RoundID
	if roundID == "" {
		roundID = req.TxnID
	}
	if c.exists(ctx, account, bonusKey) {
		return errResp(errDuplicateBonus)
	}
	return c.locked(account, func(ctx context.Context) response {
		l := logx.WithContext(ctx)
		tag := "[cb|wc|u=" + account + "|k=" + req.TxnID + "]"
		if c.exists(ctx, account, bonusKey) {
			return errResp(errDuplicateBonus)
		}
		if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vwc.Code, Username: account, GameKey: game, OrderKey: req.TxnID, RoundNo: roundID}); err != nil {
			l.Errorf("%s bonus create order failed: %v", tag, err)
			c.failed(account, roundID, bonusKey, req, "CreateOrder failed: "+err.Error())
			return errResp(errUnknown)
		}
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vwc.Code, Username: account, GameKey: game, OrderKey: req.TxnID, Payout: req.Amount})
		if err != nil {
			l.Errorf("%s bonus settle failed: %v", tag, err)
			c.failed(account, roundID, bonusKey, req, "SettleOrder failed: "+err.Error())
			return errResp(errUnknown)
		}
		if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vwc.Code, Username: account, GameKey: game, OrderKey: req.TxnID, Valid: 0}); err != nil {
			l.Infof("%s bonus confirm valid failed (ignored): %v", tag, err)
		}
		resp := okResp(settled.Yuan)
		now := time.Now()
		c.f.Orders().Save(ctx, &orders.Info{
			TransId: bonusKey, OrderID: req.TxnID, UserID: account, RoundID: roundID, GameID: game, Amount: money.ToMinor(req.Amount),
			TransType: "bonus", BalanceNew: settled.Minor, IntTransId: sc.ID.String(), WalletLogId: strconv.FormatInt(settled.OrderID, 10),
			Status: orders.StatusSettled, CreateTime: now, UpdateTime: now,
		}, req, resp, "")
		return resp
	})
}

// Resettle is a sportsbook re-settlement. It sends the wallet the difference between the new payout and the one credited
// before (is_cancel 1 voids the earlier payout, so the new one is 0), as the legacy gateway did.
func Resettle(ctx context.Context, sc *svc.ServiceContext, _ *types.WcReq) any {
	var req resettleReq
	c, deny := start(ctx, sc, &req)
	if deny != nil {
		return deny
	}
	account := sc.WCUsers.LoginName(ctx, req.UserID)
	resettleKey := "resettle_" + req.TxnID
	replay := func(ctx context.Context) (response, bool) {
		if o, _ := c.f.Orders().ByTransID(ctx, account, resettleKey); o != nil {
			return okResp(money.ToYuan(o.BalanceNew)), true
		}
		return response{}, false
	}
	if r, ok := replay(ctx); ok {
		return r
	}
	// the original order gives the game, the earlier credit the amount paid so far
	game := ""
	prevCredited := 0.0
	if orig, _ := c.f.Orders().ByTransID(ctx, account, req.TxnID); orig != nil {
		game = orig.GameID
	}
	if prev, _ := c.f.Orders().ByTransID(ctx, account, "credit_"+req.TxnID); prev != nil {
		prevCredited = money.ToYuan(prev.Amount)
	}
	return c.locked(account, func(ctx context.Context) response {
		if r, ok := replay(ctx); ok {
			return r
		}
		newAmount := req.Amount
		if req.IsCancel == 1 {
			newAmount = 0
		}
		// nothing to change
		if newAmount == prevCredited {
			bal := 0.0
			if b, err := c.f.BalanceOf(ctx, vwc.Code, account, ""); err == nil {
				bal = b.Yuan
			}
			return okResp(bal)
		}
		settled, err := c.f.Resettle(ctx, walletflow.ResettleIn{VenCode: vwc.Code, Username: account, GameKey: game, OrderKey: req.TxnID, Payout: newAmount - prevCredited})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|wc|u=%s|k=%s] resettle failed: %v", account, req.TxnID, err)
			c.failed(account, req.TxnID, resettleKey, req, "ResettleOrder failed: "+err.Error())
			return errResp(errInvalidCredit)
		}
		transType := "resettle_credit"
		if req.IsCancel == 1 || newAmount < prevCredited {
			transType = "resettle_debit"
		}
		resp := okResp(settled.Yuan)
		now := time.Now()
		c.f.Orders().Save(ctx, &orders.Info{
			TransId: resettleKey, OrderID: req.TxnID, UserID: account, RoundID: req.TxnID, GameID: game, Amount: money.ToMinor(newAmount),
			TransType: transType, BalanceNew: settled.Minor, IntTransId: sc.ID.String(), WalletLogId: strconv.FormatInt(settled.OrderID, 10),
			Status: orders.StatusSettled, CreateTime: now, UpdateTime: now,
		}, req, resp, "")
		return resp
	})
}
