// Package bsg holds the logic behind BSG (Backseat)'s wallet callbacks: balance, withdraw (a stake), deposit (a win) and
// rollback. A failure is an HTTP status with {code, message}; a success is {balance, currency} with the balance in integer
// minor units (150 = 1.50).
//
// A withdraw opens an order under its transactionId. A deposit settles the round's order; a round can be paid several times
// (cascading or bonus wins), so a deposit on an already paid round takes the earlier payout back and settles the order again
// with the running total. A rollback reverses a withdraw, taking back its payout first when the round was already paid. A
// repeated transactionId is answered with the balance its first answer left.
package bsg

import (
	"context"
	"errors"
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
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vbsg "oa.98ent.com/p9/game-connector/pkg/vendors/bsg"

	"github.com/zeromicro/go-zero/core/logx"
)

// BSG's error codes.
const (
	errUnknown           = "ERROR_UNKNOWN_ERROR"
	errBadRequest        = "ERROR_BAD_REQUEST"
	errInvalidSession    = "ERROR_INVALID_SESSION"
	errInsufficientFunds = "ERROR_TRANSACTION_INSUFFICIENT_FUNDS"
	errWithdrawNotFound  = "ERROR_ROLLBACK_TRANSACTION_NOT_FOUND"
)

// The paths the signature covers.
const (
	pathBalance  = "/bsg/wallet/balance"
	pathWithdraw = "/bsg/wallet/withdraw"
	pathDeposit  = "/bsg/wallet/deposit"
	pathRollback = "/bsg/wallet/rollback"
)

type errorRsp struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func refuse(status int, code, msg string) any {
	return vendorhttp.Status{Code: status, Body: errorRsp{Code: code, Message: msg}}
}

// BadBody is what a body that is not JSON gets.
var BadBody = refuse(http.StatusBadRequest, errBadRequest, "invalid request")

var badSession = refuse(http.StatusUnauthorized, errInvalidSession, "invalid session")

type balanceRsp struct {
	Balance  int64  `json:"balance"`
	Currency string `json:"currency"`
}

// minor is a balance in yuan as the integer minor units BSG speaks; floored so a balance never exceeds what the player has.
func minor(yuan float64) int64 { return money.FloorMinor(yuan, 2) }

func fromMinor(v int64) float64 { return float64(v) / 100 }

// authorize checks the Public-Key and Signature headers; it returns the refusal to answer with, or nil.
func authorize(ctx context.Context, sc *svc.ServiceContext, path string) any {
	cfg, err := vendorcfg.Load[vbsg.Config](ctx, sc.VendorCfg, vbsg.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|bsg] config unavailable, request refused: %v", err)
		return refuse(http.StatusUnauthorized, vbsg.ErrInvalidPublicKey, "authentication failed")
	}
	if code := cfg.Verify(vendorhttp.Header(ctx, "Public-Key"), vendorhttp.Header(ctx, "Signature"), http.MethodPost, path, vendorhttp.Body(ctx)); code != "" {
		return refuse(http.StatusUnauthorized, code, "authentication failed")
	}
	return nil
}

// failed records a failed wallet call in the audit table only.
func failed(ctx context.Context, sc *svc.ServiceContext, player, roundID, transID string, req any, reason string) {
	sc.Flow.Orders().Failed(ctx, &orders.Info{UserID: player, RoundID: roundID, TransId: transID, IntTransId: sc.ID.String(), CreateTime: time.Now()}, req, reason)
}

// Balance answers the player's balance; the session must belong to the player.
func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.BsgBalanceReq) any {
	if deny := authorize(ctx, sc, pathBalance); deny != nil {
		return deny
	}
	if sess, _ := sc.BSGSessions.Find(ctx, req.SessionId); sess == nil || sess.PlayerID != req.PlayerId {
		return badSession
	}
	bal, err := sc.Flow.BalanceOf(ctx, vbsg.Code, req.PlayerId, req.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|bsg|u=%s] balance failed: %v", req.PlayerId, err)
		return refuse(http.StatusInternalServerError, errUnknown, "balance query failed")
	}
	return balanceRsp{Balance: minor(bal.Yuan), Currency: bal.Currency}
}

var (
	errFunds    = errors.New("bsg: insufficient balance")
	errRollback = errors.New("bsg: taking the earlier payout back failed")
)

// refused is an answer given without moving money: a bad key or signature, a dead session, an unknown withdraw.
type refused struct{ r any }

func (*refused) Error() string { return "bsg: refused" }

// TxWallet is BSG's side of a withdraw or a deposit (handler/callback.Vendor): the header check at Path and the replies.
// Failure is what a failed call answers ("withdraw failed", "deposit failed").
type TxWallet struct{ Path, Failure string }

func (w TxWallet) Open(ctx context.Context, sc *svc.ServiceContext, req *types.BsgTxReq) (*types.BsgTxReq, error) {
	if deny := authorize(ctx, sc, w.Path); deny != nil {
		return nil, &refused{deny}
	}
	return req, nil
}

func (w TxWallet) Reply(_ context.Context, req *types.BsgTxReq, res callback.Result, err error) any {
	ccy := ""
	if req != nil {
		ccy = req.Currency
	}
	return answer(res, err, ccy, w.Failure)
}

// RollbackWallet is the same for a rollback, which carries no currency: a repeat answers in the currency of its record.
type RollbackWallet struct{}

func (RollbackWallet) Open(ctx context.Context, sc *svc.ServiceContext, req *types.BsgRollbackReq) (*types.BsgRollbackReq, error) {
	if deny := authorize(ctx, sc, pathRollback); deny != nil {
		return nil, &refused{deny}
	}
	return req, nil
}

func (RollbackWallet) Reply(_ context.Context, _ *types.BsgRollbackReq, res callback.Result, err error) any {
	ccy := ""
	if res.Row != nil {
		ccy = res.Row.Currency
	}
	return answer(res, err, ccy, "rollback failed")
}

func answer(res callback.Result, err error, ccy, failure string) any {
	var ref *refused
	switch {
	case errors.As(err, &ref):
		return ref.r
	case errors.Is(err, errFunds):
		return refuse(http.StatusOK, errInsufficientFunds, "insufficient balance")
	case errors.Is(err, callback.ErrLock):
		return refuse(http.StatusInternalServerError, errUnknown, "lock timeout")
	case err != nil:
		return refuse(http.StatusInternalServerError, errUnknown, failure)
	case res.Duplicate: // a repeat gets the balance its first answer left
		return balanceRsp{Balance: minor(money.ToYuan(res.Row.BalanceNew)), Currency: ccy}
	}
	return balanceRsp{Balance: minor(res.After.Yuan), Currency: res.After.Currency}
}

// respond is the answer stored with the audit row.
func respond(res callback.Result) any {
	return balanceRsp{Balance: minor(res.After.Yuan), Currency: res.After.Currency}
}

// shape is what the audit rows of all three calls share: BSG's game id, no game key, the wallet's currency, no balance before.
func shape(game, transType string) func(*orders.Info, callback.Result) {
	return func(row *orders.Info, res callback.Result) {
		row.TransType, row.GameID, row.GameKey, row.Currency, row.Balance = transType, game, "", res.After.Currency, 0
	}
}

// takeBack takes a paid round's payout back before it is settled again or cancelled: a failure is answered and kept as a
// failure row. Amount 0 is a valid rollback (a loss). A deposit also accepts "the order is not settled any more" (openOK);
// a rollback does not.
func takeBack(ctx context.Context, sc *svc.ServiceContext, tag string, req any, player, round, transID string, openOK bool, in walletflow.RollbackIn) error {
	if _, err := sc.Flow.Rollback(ctx, in); err != nil && !(openOK && errors.Is(err, wallet.ErrInvalidOrderStatus)) {
		logx.WithContext(ctx).Errorf("%s rollback of the earlier payout failed: %v", tag, err)
		failed(ctx, sc, player, round, transID, req, "RollbackOrder failed: "+err.Error())
		return errRollback
	}
	return nil
}

// Withdraw takes a stake. It needs a live session (deposit and rollback do not).
func Withdraw(ctx context.Context, sc *svc.ServiceContext, req *types.BsgTxReq) (callback.Result, error) {
	bet := fromMinor(req.Amount)
	if req.FreeSpinsCampaignId != "" {
		// A free-spin stake is funded by the operator: the vendor still sends the campaign's bet value as the amount, but the
		// player is never debited. The order is kept (at zero) so the deposit that follows has something to settle.
		bet = 0
	}
	e := callback.Event{
		Vendor: vbsg.Code, Account: req.PlayerId, Key: req.TransactionId, OrderKey: req.TransactionId, RoundID: req.GameRoundId,
		RoundNo: req.GameRoundId, GameKey: req.GameId, Currency: req.Currency, Amount: money.ToMinor(bet), Request: req,
		FastDuplicate: true, ReadBalance: true, FailRow: true, Response: respond, Audit: shape(req.GameId, "bet"),
	}
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		if sess, _ := sc.BSGSessions.Find(ctx, req.SessionId); sess == nil || sess.PlayerID != req.PlayerId {
			return &refused{badSession}
		}
		return nil
	}
	e.BeforeMoney = func(_ context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if minor(bal.Yuan) < minor(bet) {
			return callback.Fill{}, errFunds
		}
		return callback.Fill{}, nil
	}
	return sc.Callback.Bet(ctx, e)
}

// Deposit pays a win. A later deposit on a paid round re-settles it to the running total.
func Deposit(ctx context.Context, sc *svc.ServiceContext, req *types.BsgTxReq) (callback.Result, error) {
	f := sc.Flow
	// the round's bet is what is settled; found before the lock, as the legacy gateway did
	betOrder, _ := f.Orders().FirstByRoundID(ctx, req.PlayerId, req.GameRoundId)
	betAmount := 0.0
	betTransferNo := req.TransactionId
	if betOrder != nil {
		betAmount = money.ToYuan(betOrder.Amount)
		betTransferNo = betOrder.TransId
	}
	latest, _ := f.Orders().LastByRoundID(ctx, req.PlayerId, req.GameRoundId)
	alreadySettled := latest != nil && latest.Status == orders.StatusSettled
	win, prev := fromMinor(req.Amount), 0.0
	if alreadySettled {
		prev = money.ToYuan(latest.Amount)
	}
	e := callback.Event{
		Vendor: vbsg.Code, Account: req.PlayerId, Key: req.TransactionId, OrderKey: betTransferNo, RoundID: req.GameRoundId, GameKey: req.GameId,
		Currency: req.Currency, Amount: money.ToMinor(prev + win), Request: req, FastDuplicate: true, FailRow: true, Response: respond,
		Audit: shape(req.GameId, "deposit"),
	}
	if req.IsGameRoundFinished {
		valid := money.ToMinor(betAmount)
		e.Valid = &valid
	}
	if alreadySettled { // a second payment: the first is taken back, the order settled with the total
		e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
			return callback.Fill{}, takeBack(ctx, sc, "[cb|bsg|u="+req.PlayerId+"|k="+req.TransactionId+"]", req, req.PlayerId, req.GameRoundId, req.TransactionId, true,
				walletflow.RollbackIn{VenCode: vbsg.Code, Username: req.PlayerId, GameKey: req.GameId, OrderKey: betTransferNo, Currency: req.Currency, Amount: prev})
		}
	}
	return sc.Callback.Settle(ctx, e)
}

// Rollback reverses a withdraw. It carries no amount or currency: both come from the withdraw. When the round was already
// paid (the answer to the vendor was lost after a fast win) the payout is taken back first, because cancelling a settled
// order directly would leave the win in the balance and its settle fields stale; amount 0 is a valid rollback for a loss.
func Rollback(ctx context.Context, sc *svc.ServiceContext, req *types.BsgRollbackReq) (callback.Result, error) {
	f := sc.Flow
	orig, _ := f.Orders().ByTransID(ctx, req.PlayerId, req.WithdrawTransactionId)
	if orig == nil {
		return callback.Result{}, &refused{refuse(http.StatusBadRequest, errWithdrawNotFound, "withdraw transaction not found")}
	}
	none := int64(0)
	e := callback.Event{
		Vendor: vbsg.Code, Account: req.PlayerId, Key: req.TransactionId, OrderKey: req.WithdrawTransactionId, RoundID: req.GameRoundId, GameKey: req.GameId,
		Currency: orig.Currency, Amount: orig.Amount, Valid: &none, Request: req, FastDuplicate: true, FailRow: true, Response: respond,
		Audit: shape(req.GameId, "rollback"),
	}
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		// the newest record of the bet: the bet itself, or the deposit that paid it
		latest, _ := f.Orders().LastByOrderID(ctx, req.PlayerId, req.WithdrawTransactionId)
		if latest == nil || latest.Status != orders.StatusSettled {
			return callback.Fill{}, nil
		}
		return callback.Fill{}, takeBack(ctx, sc, "[cb|bsg|u="+req.PlayerId+"|k="+req.TransactionId+"]", req, req.PlayerId, req.GameRoundId, req.TransactionId, false,
			walletflow.RollbackIn{VenCode: vbsg.Code, Username: req.PlayerId, GameKey: req.GameId, OrderKey: req.WithdrawTransactionId, Currency: orig.Currency, Amount: money.ToYuan(latest.Amount)})
	}
	return sc.Callback.Cancel(ctx, e)
}
