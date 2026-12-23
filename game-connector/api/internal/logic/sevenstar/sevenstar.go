// Package sevenstar holds the logic behind SevenStar's wallet callback. SevenStar posts a signed batch of transactions
// to POST /sevenstar/transfer; each one is a BET, PAYOUT, UNFREEZE/NOWIN or CANCEL, answered with a result per
// transaction. A transaction that cannot be served gets a failed result; a wallet failure ends the call with HTTP 500
// and an empty object (SevenStar retries the batch, and every bet is checked by its bet_no so a retry is safe).
package sevenstar

import (
	"context"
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
	vss "oa.98ent.com/p9/game-connector/pkg/vendors/sevenstar"

	"github.com/zeromicro/go-zero/core/logx"
)

// scale is SevenStar's cents per yuan.
const scale = 100

// statusLost is the order status SevenStar's losing bets are recorded with (orders has no name for it).
const statusLost = 4

// transferPath is the path the signature covers.
const transferPath = "/sevenstar/transfer"

type result struct {
	CorrelationID     string `json:"correlation_id"`
	TransactionType   string `json:"transaction_type"`
	Direction         string `json:"direction"`
	Status            string `json:"status"`
	ThirdPartyOrderNo string `json:"third_party_order_no,omitempty"`
	BalanceAfter      int64  `json:"balance_after,omitempty"`
	ErrorCode         string `json:"error_code,omitempty"`
	ErrorMessage      string `json:"error_message,omitempty"`
}

type response struct {
	Code         int      `json:"code,omitempty"`
	Message      string   `json:"message"`
	BatchID      string   `json:"batch_id"`
	MerchantCode string   `json:"merchant_code"`
	Timestamp    int64    `json:"timestamp"`
	Results      []result `json:"results,omitempty"`
}

// BadBody is what a body that is not JSON gets.
var BadBody = vendorhttp.Status{Code: http.StatusBadRequest, Body: response{Code: 1001, Message: "系统内部错误"}}

// empty is the empty object that carries an HTTP error status.
func empty(code int) vendorhttp.Status { return vendorhttp.Status{Code: code, Body: struct{}{}} }

// Transfer serves one batch.
func Transfer(ctx context.Context, sc *svc.ServiceContext, req *types.SevenstarReq) any {
	cfg, err := vendorcfg.Load[vss.Config](ctx, sc.VendorCfg, vss.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|sevenstar] config unavailable, request refused: %v", err)
		return empty(http.StatusUnauthorized)
	}
	if !vss.SignatureOK(vendorhttp.Header(ctx, "X-Signature"), "POST", transferPath, vendorhttp.Header(ctx, "X-Timestamp"),
		vendorhttp.Header(ctx, "X-Nonce"), string(vendorhttp.Body(ctx)), cfg.ApiSecret) {
		return empty(http.StatusUnauthorized)
	}

	// Idempotency is per bet_no (see the bet handling below), not per batch: a retried batch finishes what the first try left.
	results := make([]result, 0, len(req.Transactions))
	for i := range req.Transactions {
		res, stop := serve(ctx, sc, req, &req.Transactions[i])
		if stop != nil {
			return stop
		}
		results = append(results, res)
	}
	return response{Message: "success", BatchID: req.BatchId, MerchantCode: req.MerchantCode, Timestamp: time.Now().UnixMilli(), Results: results}
}

// serve does one transaction under the player's lock. A non-nil stop ends the whole call.
func serve(ctx context.Context, sc *svc.ServiceContext, batch *types.SevenstarReq, txn *types.SevenstarTransaction) (res result, stop any) {
	tag := "[cb|sevenstar|u=" + txn.PlayerId + "|k=" + txn.CorrelationId + "]"
	l := logx.WithContext(ctx)
	l.Infof("%s processing type=%s amount=%d", tag, txn.TransactionType, txn.Amount)
	err := sc.Flow.WithUser(ctx, walletflow.ParseUsername(txn.PlayerId), func(ctx context.Context) error {
		res, stop = process(ctx, sc, batch, txn, tag)
		return nil
	})
	if err != nil { // could not get the player's lock
		l.Errorf("%s lock failed: %v", tag, err)
		return result{}, empty(http.StatusInternalServerError)
	}
	return res, stop
}

func failed(txn *types.SevenstarTransaction, code, msg string) result {
	return result{CorrelationID: txn.CorrelationId, TransactionType: txn.TransactionType, Direction: txn.Direction, Status: "failed", ErrorCode: code, ErrorMessage: msg}
}

func process(ctx context.Context, sc *svc.ServiceContext, batch *types.SevenstarReq, txn *types.SevenstarTransaction, tag string) (result, any) {
	f := sc.Flow
	l := logx.WithContext(ctx)
	st := sc.SevenStar

	// the player must exist
	bal, err := f.BalanceOf(ctx, vss.Code, txn.PlayerId, vss.Currency)
	if err != nil {
		l.Errorf("%s balance failed: %v", tag, err)
		return failed(txn, "ACCOUNT_NOT_FOUND", "账户不存在"), nil
	}

	// A CANCEL is found through the order_no index and an unknown order is a success, so only the other kinds need the round to exist.
	if txn.TransactionType != "BET" && txn.TransactionType != "CANCEL" {
		last, err := f.Orders().LastByRoundID(ctx, txn.PlayerId, txn.RoundNo)
		if err != nil || last == nil {
			l.Errorf("%s get last order error: %v", tag, err)
			f.Orders().Failed(ctx, &orders.Info{UserID: txn.PlayerId, RoundID: txn.RoundNo, TransId: txn.CorrelationId, IntTransId: sc.ID.String(), CreateTime: time.Now()},
				batch, "GetLastUserOrderByRoundId failed")
			return failed(txn, "GAME_NOT_FOUND", "游戏不存在"), nil
		}
	}

	newBalance := 0.0
	sfid := ""
	now := time.Now()

	switch txn.TransactionType {
	case "BET":
		if len(txn.BetOptions) == 0 {
			l.Errorf("%s BET transaction has no bet_options", tag)
			return result{}, empty(http.StatusBadRequest)
		}
		for _, bet := range txn.BetOptions {
			// A bet already taken (a retried batch) is not taken again; it is queued again only while still open.
			if existing, _ := f.Orders().ByTransID(ctx, txn.PlayerId, bet.BetNo); existing != nil {
				newBalance = float64(existing.BalanceNew) / scale
				sfid = existing.IntTransId
				if existing.Status == orders.StatusOpen {
					if err := st.Open.Enqueue(ctx, txn.PlayerId, bet.BetNo); err != nil {
						l.Errorf("%s queue bet %s failed: %v", tag, bet.BetNo, err)
					}
				}
				continue
			}
			created, err := f.Bet(ctx, walletflow.BetIn{
				VenCode: vss.Code, Username: txn.PlayerId, GameKey: txn.GameCode, OrderKey: bet.BetNo, RoundNo: txn.RoundNo,
				Currency: vss.Currency, Amount: float64(bet.BetAmount) / scale,
			})
			if err != nil {
				l.Errorf("%s createOrder service error bet=%s: %v", tag, bet.BetNo, err)
				f.Orders().Failed(ctx, &orders.Info{UserID: txn.PlayerId, RoundID: txn.RoundNo, TransId: bet.BetNo, IntTransId: sc.ID.String(), CreateTime: now},
					batch, "CreateOrder failed: "+err.Error())
				return result{}, empty(http.StatusInternalServerError)
			}
			newBalance = created.Yuan
			sfid = sc.ID.String()
			f.Orders().Save(ctx, &orders.Info{
				TransId: bet.BetNo, OrderID: bet.BetNo, RoundID: txn.RoundNo, UserID: txn.PlayerId, Currency: vss.Currency,
				Amount: bet.BetAmount * scale, TransType: "bet", GameKey: vss.GameKey,
				Balance: int64(bal.Yuan * scale), BalanceNew: int64(newBalance * scale), IntTransId: sfid,
				WalletLogId: strconv.FormatInt(created.OrderID, 10), Status: orders.StatusOpen, CreateTime: now, UpdateTime: now,
			}, batch, nil, "")
			if err := st.Open.Enqueue(ctx, txn.PlayerId, bet.BetNo); err != nil {
				l.Errorf("%s queue bet %s failed: %v", tag, bet.BetNo, err)
			}
			// order_no -> bet_no, so a later CANCEL (which only names order_no) finds the bets.
			if err := st.AddOrderBet(ctx, txn.PlayerId, txn.OrderNo, bet.BetNo, bet.BetAmount); err != nil {
				l.Errorf("%s order index write failed order_no=%s: %v", tag, txn.OrderNo, err)
			}
		}

	case "PAYOUT":
		if len(txn.BetOptions) == 0 {
			l.Errorf("%s PAYOUT transaction has no bet_options", tag)
			return result{}, empty(http.StatusBadRequest)
		}
		for _, bet := range txn.BetOptions {
			var stop any
			newBalance, sfid, stop = settleBet(ctx, sc, batch, txn, &bet, tag, float64(bet.BetAmount+bet.PayoutAmount)/scale, orders.StatusSettled, newBalance, sfid)
			if stop != nil {
				return result{}, stop
			}
		}

	case "UNFREEZE", "NOWIN":
		// Both are a settle with no payout (a loss): the stake went out with the BET, so the balance does not move.
		for _, bet := range txn.BetOptions {
			var stop any
			newBalance, sfid, stop = settleBet(ctx, sc, batch, txn, &bet, tag, 0, statusLost, newBalance, sfid)
			if stop != nil {
				return result{}, stop
			}
		}

	case "CANCEL":
		// The platform cancels a BET whose push timed out; it names only order_no. The index gives its bets, and each one
		// still open is refunded. An order we never saw is a success with the current balance.
		newBalance = bal.Yuan
		orderBets, err := st.OrderBets(ctx, txn.PlayerId, txn.OrderNo)
		if err != nil {
			l.Errorf("%s CANCEL read order index failed order_no=%s: %v", tag, txn.OrderNo, err)
			return result{}, empty(http.StatusInternalServerError)
		}
		for betNo, cents := range orderBets {
			if !st.IsOpen(ctx, txn.PlayerId, betNo) { // settled or cancelled already
				continue
			}
			cancelled, err := f.Cancel(ctx, walletflow.CancelIn{
				VenCode: vss.Code, Username: txn.PlayerId, GameKey: txn.GameCode, OrderKey: betNo,
				Currency: vss.Currency, Refund: float64(cents) / scale,
			})
			if err != nil {
				l.Errorf("%s cancelOrder error bet=%s: %v", tag, betNo, err)
				return result{}, empty(http.StatusInternalServerError)
			}
			newBalance = cancelled.Yuan
			sfid = sc.ID.String()
			f.Orders().Save(ctx, &orders.Info{
				TransId: betNo, OrderID: betNo, RoundID: txn.RoundNo, UserID: txn.PlayerId, Currency: vss.Currency,
				Amount: cents, TransType: "cancel", GameKey: vss.GameKey, BalanceNew: int64(newBalance * scale), IntTransId: sfid,
				WalletLogId: strconv.FormatInt(cancelled.OrderID, 10), Status: orders.StatusCancelled, CreateTime: now, UpdateTime: now,
			}, batch, nil, "")
			if err := setStatus(ctx, f, txn.PlayerId, betNo, orders.StatusCancelled, int64(newBalance*scale)); err != nil {
				l.Errorf("%s update cancelled bet %s failed: %v", tag, betNo, err)
			}
			if err := st.Open.Dequeue(ctx, txn.PlayerId, betNo); err != nil {
				l.Errorf("%s dequeue bet %s failed: %v", tag, betNo, err)
			}
		}
	}

	return result{
		CorrelationID: txn.CorrelationId, TransactionType: txn.TransactionType, Direction: txn.Direction, Status: "success",
		ThirdPartyOrderNo: sfid, BalanceAfter: money.FloorMinor(newBalance, 2),
	}, nil
}

// statusUpdater is what the real order store offers beyond walletflow.Orders: rewriting the status of a cached order.
type statusUpdater interface {
	UpdateStatus(ctx context.Context, userID, transID string, status int, balanceNew int64) error
}

// setStatus rewrites the cached record of a bet (nothing happens when the order store cannot).
func setStatus(ctx context.Context, f *walletflow.Flow, player, betNo string, status int, balanceNew int64) error {
	if u, ok := f.Orders().(statusUpdater); ok {
		return u.UpdateStatus(ctx, player, betNo, status, balanceNew)
	}
	return nil
}

// settleBet settles one bet with the given payout (yuan, 0 for a loss) and records it with status (settled or lost).
// A bet that is already settled or lost (a retried PAYOUT or UNFREEZE) answers with what it was settled with.
func settleBet(ctx context.Context, sc *svc.ServiceContext, batch *types.SevenstarReq, txn *types.SevenstarTransaction, bet *types.SevenstarBetOption,
	tag string, payout float64, status int, newBalance float64, sfid string) (float64, string, any) {
	f := sc.Flow
	l := logx.WithContext(ctx)
	if existing, _ := f.Orders().ByTransID(ctx, txn.PlayerId, bet.BetNo); existing != nil && (existing.Status == orders.StatusSettled || existing.Status == statusLost) {
		return float64(existing.BalanceNew) / scale, existing.IntTransId, nil
	}
	settled, err := f.Settle(ctx, walletflow.SettleIn{
		VenCode: vss.Code, Username: txn.PlayerId, GameKey: txn.GameCode, OrderKey: bet.BetNo, Currency: vss.Currency, Payout: payout,
	})
	if err != nil {
		l.Errorf("%s settleOrder (%s) service error bet=%s: %v", tag, txn.TransactionType, bet.BetNo, err)
		if txn.TransactionType == "PAYOUT" {
			f.Orders().Failed(ctx, &orders.Info{UserID: txn.PlayerId, RoundID: txn.RoundNo, TransId: bet.BetNo, IntTransId: sc.ID.String(), CreateTime: time.Now()},
				batch, "SettleOrder failed: "+err.Error())
		}
		return newBalance, sfid, empty(http.StatusInternalServerError)
	}
	bal := settled.Yuan
	if err := f.ConfirmValid(ctx, walletflow.ConfirmIn{
		VenCode: vss.Code, Username: txn.PlayerId, GameKey: txn.GameCode, OrderKey: bet.BetNo, Valid: float64(bet.ValidBetAmount) / scale,
	}); err != nil {
		l.Infof("%s %s confirm valid failed (ignored) bet=%s: %v", tag, txn.TransactionType, bet.BetNo, err)
	}
	id := sc.ID.String()
	now := time.Now()
	f.Orders().Save(ctx, &orders.Info{
		TransId: bet.BetNo, OrderID: bet.BetNo, RoundID: txn.RoundNo, UserID: txn.PlayerId, Currency: vss.Currency,
		Amount: bet.BetAmount, TransType: "settle", GameKey: vss.GameKey, BalanceNew: int64(bal * scale), IntTransId: id,
		WalletLogId: strconv.FormatInt(settled.OrderID, 10), Status: orders.StatusSettled, CreateTime: now, UpdateTime: now,
	}, batch, nil, "")
	// the bet's own record now reads settled (or lost)
	if err := setStatus(ctx, f, txn.PlayerId, bet.BetNo, status, int64(bal*scale)); err != nil {
		l.Errorf("%s update settled bet %s failed: %v", tag, bet.BetNo, err)
	}
	if err := sc.SevenStar.Open.Dequeue(ctx, txn.PlayerId, bet.BetNo); err != nil {
		l.Errorf("%s dequeue bet %s failed: %v", tag, bet.BetNo, err)
	}
	return bal, id, nil
}
