// Package saba holds the logic behind SABA's sportsbook wallet callbacks. Every request is {"key": vendor id, "message": {...}}; the
// answer is always HTTP 200 JSON with a string "status" ("0" ok). A bet is the order refId, kept in the order list under the player's
// "user<id>" name; every other operation (a confirm, a settlement, an adjustment) leaves a record under its own key there, which is
// how a retry is recognised.
package saba

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vsb "oa.98ent.com/p9/game-connector/pkg/vendors/saba"

	"github.com/zeromicro/go-zero/core/logx"
)

const venCode = vsb.Code

// BadBody is what a body that cannot be read gets.
func BadBody() any { return StatusResp{Status: StatusSystemError, Msg: "System error"} }

func tryLater() StatusResp {
	return StatusResp{Status: StatusTryAgainLater, Msg: "Unable To Processed. Please Try Again Later"}
}

func systemErr() StatusResp { return StatusResp{Status: StatusSystemError, Msg: "System Error"} }

func paramIncorrect() StatusResp {
	return StatusResp{Status: StatusParamIncorrect, Msg: "Parameter(s) Incorrect"}
}

// trunc is the legacy int64(amount * scale) (it truncates).
func trunc(v float64) int64 { return int64(v * money.Scale) }

func roundMinor(v float64) int64 { return int64(math.Round(v * money.Scale)) }

// begin reads the envelope and checks the vendor key. On failure it returns the answer to give.
func begin(ctx context.Context, sc *svc.ServiceContext, body []byte) (*Request, any) {
	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, StatusResp{Status: StatusParamIncorrect, Msg: "Invalid JSON"}
	}
	cfg, err := vendorcfg.Load[vsb.Config](ctx, sc.VendorCfg, vsb.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|saba] no config: %v", err)
		return nil, StatusResp{Status: StatusInvalidAuthKey, Msg: "Invalid Authentication Key"}
	}
	if req.Key != cfg.VendorID {
		return nil, StatusResp{Status: StatusInvalidAuthKey, Msg: "Invalid Authentication Key"}
	}
	return &req, nil
}

// message decodes the envelope message into out; ok is false when it is not valid JSON of that shape.
func message(req *Request, out any) bool { return json.Unmarshal(req.Message, out) == nil }

func loginName(ctx context.Context, sc *svc.ServiceContext, playerID string) string {
	return sc.SabaState.UserName(ctx, playerID)
}

func ords(sc *svc.ServiceContext) walletflow.Orders { return sc.Flow.Orders() }

// locked runs fn under the player's wallet lock; a lock that cannot be had is a "try again later".
func locked(ctx context.Context, sc *svc.ServiceContext, account string, fn func(ctx context.Context) any) any {
	var out any
	err := sc.Flow.WithUser(ctx, walletflow.ParseUsername(account), func(ctx context.Context) error { out = fn(ctx); return nil })
	if err != nil {
		logx.WithContext(ctx).Errorf("[saba|u=%s] acquireLock failed: %v", account, err)
		return tryLater()
	}
	return out
}

// trackOrder writes an audit-only record for a failed wallet call.
func trackOrder(ctx context.Context, sc *svc.ServiceContext, userID, roundID, extTransID string, req any, reason string) {
	ords(sc).Failed(ctx, &orders.Info{IntTransId: sc.ID.String(), UserID: userID, RoundID: roundID, TransId: extTransID}, req, reason)
}

// opDone reports whether the operation recorded under key was already applied.
func opDone(ctx context.Context, sc *svc.ServiceContext, account, key string) (bool, error) {
	o, err := ords(sc).ByTransID(ctx, account, key)
	if err != nil {
		return false, err
	}
	return o != nil, nil
}

// markOpDone records that the operation under key was applied. It is called only after the wallet call succeeded, so a failed attempt
// can be retried.
func markOpDone(ctx context.Context, sc *svc.ServiceContext, req *Request, account, key, gameID string, balance float64) {
	ords(sc).Save(ctx, &orders.Info{
		TransId: key, OrderID: key, UserID: account, RoundID: key, GameID: gameID, TransType: "op",
		BalanceNew: roundMinor(balance), IntTransId: sc.ID.String(), Status: 3, CreateTime: time.Now(),
	}, req, StatusResp{Status: StatusSuccess}, "")
}

// saveTxnOrder records one processed settlement operation (also used for the idempotency keys).
func saveTxnOrder(ctx context.Context, sc *svc.ServiceContext, req *Request, account, transID, txIDStr, gameID, transType string, amount float64, rsp *walletflow.Balance) {
	ords(sc).Save(ctx, &orders.Info{
		TransId: transID, OrderID: txIDStr, UserID: account, RoundID: txIDStr, GameID: gameID, Amount: roundMinor(amount), TransType: transType,
		BalanceNew: rsp.Minor, IntTransId: sc.ID.String(), WalletLogId: strconv.FormatInt(rsp.OrderID, 10), Status: 3, CreateTime: time.Now(),
	}, req, StatusResp{Status: StatusSuccess}, "")
}

// debit opens a bet order on the lobby game and records it in the order list. A failure comes back as the answer to give: 502 for
// a wallet that refuses for lack of funds, else 506.
func debit(ctx context.Context, sc *svc.ServiceContext, req *Request, account, transferNo, roundNo string, amount float64) (*walletflow.Balance, string, any) {
	rsp, err := sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: venCode, Username: account, GameKey: "lobby", OrderKey: transferNo, RoundNo: roundNo, Amount: amount, At: time.Now()})
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|saba|u=%s|k=%s] Debit CreateOrder failed txn=%s: %v", account, transferNo, transferNo, err)
		trackOrder(ctx, sc, account, roundNo, transferNo, req, "CreateOrder failed: "+fmt.Sprintf("%v", err))
		if walletflow.IsInsufficientBalance(err) || strings.Contains(err.Error(), "insufficient balance") {
			// a concurrent debit passed the pre-lock balance check but the wallet (the authoritative check) refused this one
			return nil, "", StatusResp{Status: StatusInsufficientFunds, Msg: "Player Has Insufficient Funds"}
		}
		return nil, "", tryLater()
	}
	sfid := sc.ID.String()
	ords(sc).Save(ctx, &orders.Info{
		TransId: transferNo, OrderID: transferNo, UserID: account, RoundID: roundNo, GameID: "lobby", Amount: trunc(amount), Currency: rsp.Currency,
		TransType: "bet", Balance: rsp.Minor, BalanceNew: rsp.Minor, IntTransId: sfid, WalletLogId: strconv.FormatInt(rsp.OrderID, 10),
		Status: 1, CreateTime: time.Now(),
	}, req, BalanceResp{Status: StatusSuccess, Balance: rsp.Yuan}, "")
	return rsp, sfid, nil
}

func balanceOf(ctx context.Context, sc *svc.ServiceContext, account string) (*walletflow.Balance, error) {
	return sc.Flow.BalanceOf(ctx, venCode, account, "")
}

// ---- getbalance -----------------------------------------------------------------------------------

func GetBalance(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg GetBalanceMessage
	if !message(req, &msg) {
		return StatusResp{Status: StatusParamIncorrect, Msg: "Invalid message"}
	}
	if msg.UserID == "" {
		return StatusResp{Status: StatusParamIncorrect, Msg: "userId is required"}
	}
	account := loginName(ctx, sc, msg.UserID)
	bal, err := balanceOf(ctx, sc, account)
	if err != nil {
		logx.WithContext(ctx).Errorf("[saba] balance failed: %v", err)
		return StatusResp{Status: StatusSystemError, Msg: "System error"}
	}
	gmtMinus4 := time.FixedZone("GMT-4", -4*3600)
	return GetBalanceResp{Status: StatusSuccess, UserID: msg.UserID, Balance: bal.Yuan, BalanceTs: time.Now().In(gmtMinus4).Format("2006-01-02T15:04:05.000-07:00")}
}

// ---- placebet / confirmbet / cancelbet ------------------------------------------------------------

func PlaceBet(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg PlaceBetMessage
	if !message(req, &msg) {
		return paramIncorrect()
	}
	transferNo := msg.RefID
	roundNo := strconv.FormatInt(msg.MatchID, 10)
	account := loginName(ctx, sc, msg.UserID)

	if _, err := balanceOf(ctx, sc, account); err != nil {
		logx.WithContext(ctx).Errorf("[cb|saba|u=%s] Balance BalanceV1 failed player=%s: %v", account, msg.UserID, err)
		return tryLater()
	}
	return locked(ctx, sc, account, func(ctx context.Context) any {
		// The bet is saved under refId (not operationId), so that is the idempotency key.
		existing, err := ords(sc).ByTransID(ctx, account, transferNo)
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|saba|u=%s] GetUserOrderByTransId failed txn=%s: %v", account, transferNo, err)
			return tryLater()
		}
		if existing != nil { // a duplicate: replay the original reply
			return PlaceBetResp{Status: StatusSuccess, RefID: msg.RefID, LicenseeTxID: existing.IntTransId}
		}
		_, sfid, fail := debit(ctx, sc, req, account, transferNo, roundNo, msg.DebitAmount)
		if fail != nil {
			return fail
		}
		// the same id as the saved order, so a duplicate PlaceBet replays it
		if err := sc.SabaState.SetBet(ctx, msg.RefID, sfid+"|"+roundNo); err != nil {
			logx.WithContext(ctx).Errorf("[cb|saba|u=%s] storing the ticket failed refId=%s: %v", account, msg.RefID, err)
			return systemErr()
		}
		return PlaceBetResp{Status: StatusSuccess, RefID: msg.RefID, LicenseeTxID: sfid}
	})
}

func ConfirmBet(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg ConfirmBetMessage
	if !message(req, &msg) {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	bal, err := balanceOf(ctx, sc, account)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|saba|u=%s] Balance BalanceV1 failed player=%s: %v", account, msg.UserID, err)
		return tryLater()
	}
	final := bal.Yuan

	return locked(ctx, sc, account, func(ctx context.Context) any {
		for i := range msg.Txns {
			txn := msg.Txns[i]

			// Idempotency: skip a ticket this ConfirmBet already applied (SABA retries on timeout).
			confirmKey := "confirm_" + msg.OperationID + "_" + txn.RefID
			done, err := opDone(ctx, sc, account, confirmKey)
			if err != nil {
				logx.WithContext(ctx).Errorf("[saba|confirmbet|u=%s] idempotency lookup failed refId=%s: %v", account, txn.RefID, err)
				return tryLater()
			}
			if done {
				continue
			}
			txID, err := sc.SabaState.Bet(ctx, txn.RefID)
			if err != nil {
				return systemErr()
			}
			if txID == "" {
				continue
			}
			parts := strings.Split(txID, "|")
			roundNo := ""
			if len(parts) > 1 {
				roundNo = parts[1]
			}
			transferNo := txn.RefID

			if txn.CreditAmount != 0 {
				txIDStr := strconv.FormatInt(txn.TxID, 10)
				if _, _, fail := debit(ctx, sc, req, account, txIDStr, roundNo, txn.DebitAmount); fail != nil {
					return fail
				}
				// Odds changed in the player's favour / stake refunded: credit the player.
				origOrder, err := ords(sc).ByTransID(ctx, account, txIDStr)
				if err != nil || origOrder == nil {
					logx.WithContext(ctx).Errorf("[saba|confirmbet|u=%s] original order lookup failed refId=%s: %v", account, transferNo, err)
					return tryLater()
				}
				settled, err := sc.Flow.Settle(ctx, walletflow.SettleIn{VenCode: venCode, Username: account, GameKey: origOrder.GameID, OrderKey: txIDStr, Payout: txn.CreditAmount})
				if err != nil {
					logx.WithContext(ctx).Errorf("[saba|confirmbet|u=%s] SettleOrder failed refId=%s: %v", account, transferNo, err)
					trackOrder(ctx, sc, account, roundNo, transferNo, req, "SettleOrder failed: "+err.Error())
					return tryLater()
				}
				final = settled.Yuan
			}
			markOpDone(ctx, sc, req, account, confirmKey, "lobby", final)
		}
		return BalanceResp{Status: StatusSuccess, Balance: final}
	})
}

func CancelBet(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg CancelBetMessage
	if !message(req, &msg) {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	return locked(ctx, sc, account, func(ctx context.Context) any {
		// Start from the current balance, so a fully duplicate or nothing-to-cancel request still replies with it.
		bal, err := balanceOf(ctx, sc, account)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|cancelbet|u=%s] BalanceV1 failed player=%s: %v", account, msg.UserID, err)
			return tryLater()
		}
		final := bal.Yuan
		for i := range msg.Txns {
			txn := msg.Txns[i]
			transferNo := txn.RefID

			// Idempotency: a retry after a successful cancel must not cancel again.
			cancelKey := "cancel_" + msg.OperationID + "_" + transferNo
			done, err := opDone(ctx, sc, account, cancelKey)
			if err != nil {
				logx.WithContext(ctx).Errorf("[saba|cancelbet|u=%s] idempotency lookup failed refId=%s: %v", account, transferNo, err)
				return tryLater()
			}
			if done {
				continue
			}
			orig, err := ords(sc).ByTransID(ctx, account, transferNo)
			if err != nil {
				logx.WithContext(ctx).Errorf("[saba|cancelbet|u=%s] original order lookup failed refId=%s: %v", account, transferNo, err)
				return tryLater()
			}
			if orig == nil {
				// PlaceBet never debited (it timed out, say): nothing to give back, so report success.
				logx.WithContext(ctx).Infof("[saba|cancelbet|u=%s] no order to cancel refId=%s", account, transferNo)
				continue
			}
			rsp, err := sc.Flow.Cancel(ctx, walletflow.CancelIn{VenCode: venCode, Username: account, GameKey: "lobby", OrderKey: transferNo, Refund: txn.CreditAmount})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|saba|u=%s|k=%s] Rollback CancelOrder failed original=%s: %v", account, transferNo, transferNo, err)
				trackOrder(ctx, sc, account, orig.RoundID, transferNo, req, "CancelOrder failed: "+fmt.Sprintf("%v", err))
				return systemErr()
			}
			final = rsp.Yuan
			markOpDone(ctx, sc, req, account, cancelKey, orig.GameID, final)
		}
		return BalanceResp{Status: StatusSuccess, Balance: final}
	})
}

// ---- settle / resettle / unsettle -----------------------------------------------------------------

// Settle serves /settle, /resettle and /unsettle: the action in the message says which.
func Settle(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg SettleMessage
	if !message(req, &msg) || msg.OperationID == "" || len(msg.Txns) == 0 {
		return paramIncorrect()
	}
	var process func(context.Context, *svc.ServiceContext, *Request, string, SettleTxn) *StatusResp
	switch msg.Action {
	case "Settle":
		process = settleTxn
	case "Unsettle":
		process = unsettleTxn
	case "Resettle":
		process = resettleTxn
	default:
		return paramIncorrect()
	}
	// Process every txn, so one bad ticket does not hold up the rest of the batch. Each ticket is recorded under its own key, so when
	// SABA retries the whole batch the tickets that already succeeded are skipped.
	var firstFail *StatusResp
	for i := range msg.Txns {
		if fail := process(ctx, sc, req, msg.OperationID, msg.Txns[i]); fail != nil && firstFail == nil {
			firstFail = fail
		}
	}
	if firstFail != nil {
		return *firstFail
	}
	return StatusResp{Status: StatusSuccess}
}

// settledKey is the per-ticket marker of what is currently credited for a ticket. It is keyed by refId only (not operationId), because
// Unsettle and Resettle arrive with a different operationId than the Settle they act on. The newest entry wins; Unsettle writes a
// zero-amount entry.
func settledKey(transferNo string) string { return "settled_" + transferNo }

func laterResp() *StatusResp {
	return &StatusResp{Status: StatusTryAgainLater, Msg: "Unable to process, please try again later"}
}

// inTxn runs fn under the player's lock, for one ticket of a batch (the lock is released after each ticket, not held for the batch).
func inTxn(ctx context.Context, sc *svc.ServiceContext, account string, fn func(ctx context.Context) *StatusResp) *StatusResp {
	var out *StatusResp
	if err := sc.Flow.WithUser(ctx, walletflow.ParseUsername(account), func(ctx context.Context) error { out = fn(ctx); return nil }); err != nil {
		logx.WithContext(ctx).Errorf("[saba|u=%s] acquireLock failed: %v", account, err)
		return laterResp()
	}
	return out
}

// settleTxn settles one ticket. It returns nil on success (including "already done") and a failure response otherwise.
func settleTxn(ctx context.Context, sc *svc.ServiceContext, req *Request, operationID string, txn SettleTxn) *StatusResp {
	account := loginName(ctx, sc, txn.UserID)
	transferNo := txn.RefID
	txIDStr := strconv.FormatInt(txn.TxID, 10)
	opKey := "settle_" + operationID + "_" + transferNo

	return inTxn(ctx, sc, account, func(ctx context.Context) *StatusResp {
		existing, err := ords(sc).ByTransID(ctx, account, opKey)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|settle|u=%s] idempotency lookup failed refId=%s: %v", account, transferNo, err)
			return laterResp()
		}
		if existing != nil {
			return nil // applied by an earlier attempt
		}
		orig, err := ords(sc).ByTransID(ctx, account, transferNo)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|settle|u=%s] original order lookup failed refId=%s: %v", account, transferNo, err)
			return laterResp()
		}
		if orig == nil {
			// Retryable on purpose: a miss may be the cache, not a missing ticket. A ticket that never reaches us shows up in
			// GetReachLimitTrans after the retries run out.
			logx.WithContext(ctx).Errorf("[saba|settle|u=%s] original order not found refId=%s", account, transferNo)
			return laterResp()
		}
		// A Settle normally has debitAmount 0, so the stake must come from the original bet.
		betAmount := money.ToYuan(orig.Amount)

		rsp, err := sc.Flow.Settle(ctx, walletflow.SettleIn{VenCode: venCode, Username: account, GameKey: orig.GameID, OrderKey: transferNo, Payout: txn.CreditAmount})
		if err != nil {
			if errors.Is(err, wallet.ErrInvalidOrderStatus) {
				// If this ticket was settled before, this is Settle, Unsettle, Settle and the wallet refused to settle again: the
				// credit was NOT applied, so success must not be reported.
				if prior, _ := ords(sc).ByTransID(ctx, account, settledKey(transferNo)); prior != nil {
					logx.WithContext(ctx).Errorf("[saba|settle|u=%s] re-settle rejected by wallet refId=%s credit=%.2f", account, transferNo, txn.CreditAmount)
					trackOrder(ctx, sc, account, txIDStr, opKey, req, "re-settle rejected: "+err.Error())
					return laterResp()
				}
				// Otherwise the order was already settled (by the sweeper, or by an attempt whose cache write failed): success.
				logx.WithContext(ctx).Infof("[saba|settle|u=%s] order already settled refId=%s credit=%.2f", account, transferNo, txn.CreditAmount)
				return nil
			}
			logx.WithContext(ctx).Errorf("[saba|settle|u=%s] SettleOrder failed refId=%s: %v", account, transferNo, err)
			trackOrder(ctx, sc, account, txIDStr, opKey, req, "SettleOrder failed: "+err.Error())
			return laterResp()
		}
		saveTxnOrder(ctx, sc, req, account, opKey, txIDStr, orig.GameID, "settle", txn.CreditAmount, rsp)
		saveTxnOrder(ctx, sc, req, account, settledKey(transferNo), txIDStr, orig.GameID, "settle", txn.CreditAmount, rsp)
		// Not fatal: the money has already moved, so only log.
		if cvErr := sc.Flow.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: venCode, Username: account, GameKey: orig.GameID, OrderKey: transferNo, Valid: betAmount}); cvErr != nil {
			logx.WithContext(ctx).Infof("[saba|settle|u=%s] ConfirmValid failed refId=%s: %v", account, transferNo, cvErr)
		}
		return nil
	})
}

// resettleTxn reverses what the ticket was last settled for, then settles it again with the new result.
func resettleTxn(ctx context.Context, sc *svc.ServiceContext, req *Request, operationID string, txn SettleTxn) *StatusResp {
	if txn.ExtraInfo.IsOnlyWinlostDateChanged {
		return nil // only the winlost date changed: no money moves
	}
	account := loginName(ctx, sc, txn.UserID)
	transferNo := txn.RefID
	txIDStr := strconv.FormatInt(txn.TxID, 10)
	opKey := "resettle_" + operationID + "_" + transferNo
	rollbackKey := "resettle_rb_" + operationID + "_" + transferNo // set once the old settlement is reversed

	return inTxn(ctx, sc, account, func(ctx context.Context) *StatusResp {
		existing, err := ords(sc).ByTransID(ctx, account, opKey)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|resettle|u=%s] idempotency lookup failed refId=%s: %v", account, transferNo, err)
			return laterResp()
		}
		if existing != nil {
			return nil // already processed
		}
		orig, err := ords(sc).ByTransID(ctx, account, transferNo)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|resettle|u=%s] original order lookup failed refId=%s: %v", account, transferNo, err)
			return laterResp()
		}
		if orig == nil {
			logx.WithContext(ctx).Errorf("[saba|resettle|u=%s] original order not found refId=%s", account, transferNo)
			return laterResp()
		}
		betAmount := money.ToYuan(orig.Amount)

		// What is credited for this ticket now, keyed by refId (the Settle had a different operationId).
		marker, err := ords(sc).ByTransID(ctx, account, settledKey(transferNo))
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|resettle|u=%s] settle marker lookup failed refId=%s: %v", account, transferNo, err)
			return laterResp()
		}
		if marker == nil {
			logx.WithContext(ctx).Errorf("[saba|resettle|u=%s] original settlement not found refId=%s", account, transferNo)
			return laterResp()
		}
		// If a previous attempt reversed the old settlement but failed to settle again, do not reverse twice.
		rolledBack, err := ords(sc).ByTransID(ctx, account, rollbackKey)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|resettle|u=%s] rollback marker lookup failed refId=%s: %v", account, transferNo, err)
			return laterResp()
		}
		if rolledBack == nil {
			rolled, err := sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: venCode, Username: account, GameKey: orig.GameID, OrderKey: transferNo, Amount: money.ToYuan(marker.Amount)})
			if err != nil || rolled == nil {
				logx.WithContext(ctx).Errorf("[saba|resettle|u=%s] RollbackOrder failed refId=%s: %v", account, transferNo, err)
				trackOrder(ctx, sc, account, txIDStr, opKey, req, fmt.Sprintf("RollbackOrder failed: %v", err))
				return laterResp()
			}
			saveTxnOrder(ctx, sc, req, account, rollbackKey, txIDStr, orig.GameID, "resettle_rollback", money.ToYuan(marker.Amount), rolled)
		}
		rsp, err := sc.Flow.Settle(ctx, walletflow.SettleIn{VenCode: venCode, Username: account, GameKey: orig.GameID, OrderKey: transferNo, Payout: txn.Payout})
		if err != nil {
			// The old settlement was just reversed, so "already settled" means the new credit was NOT applied. Success is never
			// reported here; it is left for SABA's retry.
			logx.WithContext(ctx).Errorf("[saba|resettle|u=%s] SettleOrder failed refId=%s: %v", account, transferNo, err)
			trackOrder(ctx, sc, account, txIDStr, opKey, req, "SettleOrder failed: "+err.Error())
			return laterResp()
		}
		saveTxnOrder(ctx, sc, req, account, opKey, txIDStr, orig.GameID, "resettle", txn.CreditAmount, rsp)
		saveTxnOrder(ctx, sc, req, account, settledKey(transferNo), txIDStr, orig.GameID, "resettle", txn.CreditAmount, rsp)
		if cvErr := sc.Flow.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: venCode, Username: account, GameKey: orig.GameID, OrderKey: transferNo, Valid: betAmount}); cvErr != nil {
			logx.WithContext(ctx).Infof("[saba|resettle|u=%s] ConfirmValid failed refId=%s: %v", account, transferNo, cvErr)
		}
		return nil
	})
}

func unsettleTxn(ctx context.Context, sc *svc.ServiceContext, req *Request, operationID string, txn SettleTxn) *StatusResp {
	account := loginName(ctx, sc, txn.UserID)
	transferNo := txn.RefID
	txIDStr := strconv.FormatInt(txn.TxID, 10)
	opKey := "unsettle_" + operationID + "_" + transferNo

	return inTxn(ctx, sc, account, func(ctx context.Context) *StatusResp {
		existing, err := ords(sc).ByTransID(ctx, account, opKey)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|unsettle|u=%s] idempotency lookup failed refId=%s: %v", account, transferNo, err)
			return laterResp()
		}
		if existing != nil {
			return nil // already processed
		}
		orig, err := ords(sc).ByTransID(ctx, account, transferNo)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|unsettle|u=%s] original order lookup failed refId=%s: %v", account, transferNo, err)
			return laterResp()
		}
		if orig == nil {
			logx.WithContext(ctx).Errorf("[saba|unsettle|u=%s] original order not found refId=%s", account, transferNo)
			return laterResp()
		}
		// An Unsettle carries creditAmount 0; the amount to claw back is debitAmount.
		rb, err := sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: venCode, Username: account, GameKey: orig.GameID, OrderKey: transferNo, Amount: txn.DebitAmount})
		if err != nil || rb == nil {
			logx.WithContext(ctx).Errorf("[saba|unsettle|u=%s] RollbackOrder failed refId=%s: %v", account, transferNo, err)
			trackOrder(ctx, sc, account, txIDStr, opKey, req, fmt.Sprintf("RollbackOrder failed: %v", err))
			return laterResp()
		}
		saveTxnOrder(ctx, sc, req, account, opKey, txIDStr, orig.GameID, "unsettle", txn.DebitAmount, rb)
		// nothing is credited for the ticket any more
		saveTxnOrder(ctx, sc, req, account, settledKey(transferNo), txIDStr, orig.GameID, "unsettle", 0, rb)
		return nil
	})
}

// ---- parlay ---------------------------------------------------------------------------------------

// placeTickets opens an order for every ticket of a parlay or 3rd-party request that has none yet, and answers with the ticket map.
// It is the shared body of placebetparlay and placebet3rd, which the legacy code kept as two copies.
func placeTickets(ctx context.Context, sc *svc.ServiceContext, req *Request, msg PlaceBetParlayMessage, balCcy string) (final float64, txns []TicketInfoMapping, refused any) {
	account := loginName(ctx, sc, msg.UserID)
	txns = make([]TicketInfoMapping, 0, len(msg.Txns))
	for i := range msg.Txns {
		txn := msg.Txns[i]
		transferNo := txn.RefID
		roundNo := txn.RefID

		existing, err := ords(sc).ByTransID(ctx, account, transferNo)
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|saba|u=%s] GetUserOrderByTransId failed txn=%s: %v", account, transferNo, err)
			return 0, nil, tryLater()
		}
		if existing != nil {
			txns = append(txns, TicketInfoMapping{RefID: transferNo, LicenseeTxID: existing.IntTransId})
			continue
		}
		rsp, sfid, fail := debit(ctx, sc, req, account, transferNo, roundNo, txn.DebitAmount)
		if fail != nil {
			return 0, nil, fail
		}
		final = rsp.Yuan
		txns = append(txns, TicketInfoMapping{RefID: transferNo, LicenseeTxID: sfid})
		if err := sc.SabaState.SetBet(ctx, transferNo, sfid+"|"+transferNo); err != nil {
			logx.WithContext(ctx).Errorf("[cb|saba|u=%s] storing the ticket failed refId=%s: %v", account, transferNo, err)
		}
	}
	// the request itself is recorded under its operation id
	ords(sc).Save(ctx, &orders.Info{
		TransId: msg.OperationID, OrderID: msg.OperationID, UserID: account, RoundID: msg.OperationID, GameID: "lobby", Amount: trunc(msg.DebitAmount),
		Currency: balCcy, TransType: "bet", Balance: trunc(final), BalanceNew: trunc(final), IntTransId: sc.ID.String(), WalletLogId: msg.OperationID,
		Status: 1, CreateTime: time.Now(),
	}, req, nil, "")
	return final, txns, nil
}

func PlaceBetParlay(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg PlaceBetParlayMessage
	if !message(req, &msg) || msg.OperationID == "" || len(msg.Txns) == 0 {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	bal, err := balanceOf(ctx, sc, account)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|saba|u=%s] Balance BalanceV1 failed player=%s: %v", account, msg.UserID, err)
		return tryLater()
	}
	_, txns, fail := placeTickets(ctx, sc, req, msg, bal.Currency)
	if fail != nil {
		return fail
	}
	return PlaceBetParlayResp{Status: StatusSuccess, Txns: txns}
}

func ConfirmBetParlay(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg ConfirmBetParlayMessage
	if !message(req, &msg) || msg.OperationID == "" || len(msg.Txns) == 0 {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	// PlaceBetParlay saved each ticket under its refId (not under ConfirmBet's operationId, which differs from PlaceBet's), so every
	// ticket is looked up by txns[].refId.
	for i := range msg.Txns {
		refID := msg.Txns[i].RefID
		existing, err := ords(sc).ByTransID(ctx, account, refID)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|confirmparlay|u=%s] order lookup failed refId=%s: %v", account, refID, err)
			return tryLater()
		}
		if existing == nil {
			logx.WithContext(ctx).Errorf("[saba|confirmparlay|u=%s] no such ticket refId=%s", account, refID)
			return StatusResp{Status: StatusNoSuchTicket, Msg: "No such ticket"}
		}
	}
	bal, err := balanceOf(ctx, sc, account)
	if err != nil {
		logx.WithContext(ctx).Errorf("[saba|confirmparlay|u=%s] BalanceV1 failed: %v", account, err)
		return tryLater()
	}
	return BalanceResp{Status: StatusSuccess, Balance: bal.Yuan}
}

// ---- 3rd party ------------------------------------------------------------------------------------

// PlaceBet3rd reads its request as a parlay message, as the legacy code did (it was a copy of PlaceBetParlay).
func PlaceBet3rd(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg PlaceBetParlayMessage
	if !message(req, &msg) || msg.OperationID == "" || len(msg.Txns) == 0 {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	bal, err := balanceOf(ctx, sc, account)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|saba|u=%s] Balance BalanceV1 failed player=%s: %v", account, msg.UserID, err)
		return tryLater()
	}
	final, txns, fail := placeTickets(ctx, sc, req, msg, bal.Currency)
	if fail != nil {
		return fail
	}
	return PlaceBet3rdResp{Status: StatusSuccess, Balance: final, Txns: txns}
}

// ConfirmBet3rd is the legacy stub: it answers {} for a request it has seen, and "no such ticket" otherwise.
func ConfirmBet3rd(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg ConfirmBetParlayMessage
	if !message(req, &msg) || msg.OperationID == "" || len(msg.Txns) == 0 {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	existing, err := ords(sc).ByTransID(ctx, account, msg.OperationID)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|saba|u=%s] GetUserOrderByTransId failed txn=%s: %v", account, msg.OperationID, err)
		return tryLater()
	}
	if existing != nil {
		return ConfirmBet3rdResp{}
	}
	return StatusResp{Status: StatusNoSuchTicket, Msg: "No such ticket"}
}

// ---- Vgaming (ent) --------------------------------------------------------------------------------

func PlaceBetEnt(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg PlaceBetEntMessage
	if !message(req, &msg) || len(msg.TicketList) == 0 {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	return locked(ctx, sc, account, func(ctx context.Context) any {
		var final float64
		txns := make([]TicketInfoMapping, 0, len(msg.TicketList))
		for i := range msg.TicketList {
			ticket := msg.TicketList[i]
			transferNo := ticket.RefID
			roundNo := ticket.RefID
			// The same refId can legitimately arrive again as an additional stake, so the dedup key also carries the request's own
			// identity (round and bet time) to tell a retry from a new stake.
			betKey := "placeent_" + transferNo + "_" + msg.RoundID + "_" + msg.BetTime

			existing, err := ords(sc).ByTransID(ctx, account, transferNo)
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|saba|u=%s] GetUserOrderByTransId failed txn=%s: %v", account, transferNo, err)
				return tryLater()
			}
			if existing != nil {
				// The ticket already has a bet: a retry of a request already applied, or an additional stake on the same ticket.
				done, err := opDone(ctx, sc, account, betKey)
				if err != nil {
					logx.WithContext(ctx).Errorf("[saba|placebetent|u=%s] idempotency lookup failed refId=%s: %v", account, transferNo, err)
					return tryLater()
				}
				if !done && ticket.ActualStake != 0 {
					rsp, err := sc.Flow.Append(ctx, walletflow.AppendIn{VenCode: venCode, Username: account, GameKey: existing.GameID, OrderKey: transferNo, RoundNo: roundNo, Extra: ticket.ActualStake, At: time.Now()})
					if err != nil {
						logx.WithContext(ctx).Errorf("[saba|placebetent|u=%s] AppendBet failed refId=%s: %v", account, transferNo, err)
						trackOrder(ctx, sc, account, roundNo, transferNo, req, "AppendBet failed: "+err.Error())
						return tryLater()
					}
					final = rsp.Yuan
					markOpDone(ctx, sc, req, account, betKey, existing.GameID, final)
				}
				txns = append(txns, TicketInfoMapping{RefID: transferNo, LicenseeTxID: existing.IntTransId})
				continue
			}
			rsp, sfid, fail := debit(ctx, sc, req, account, transferNo, roundNo, ticket.ActualStake)
			if fail != nil {
				return fail
			}
			final = rsp.Yuan
			markOpDone(ctx, sc, req, account, betKey, "lobby", final)
			txns = append(txns, TicketInfoMapping{RefID: transferNo, LicenseeTxID: sfid})
			if err := sc.SabaState.SetBet(ctx, transferNo, sfid+"|"+transferNo); err != nil {
				return systemErr()
			}
		}
		return PlaceBetEntResp{Status: StatusSuccess, Balance: final, TicketList: txns, UserID: msg.UserID}
	})
}

func SettleEnt(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg SettleEntMessage
	if !message(req, &msg) || msg.RefID == "" || len(msg.TxIDs) == 0 {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	transferNo := msg.RefID
	creditKey := msg.Status + "_" + transferNo

	existing, err := ords(sc).ByTransID(ctx, account, creditKey)
	if err != nil {
		// the legacy code answered with an empty body here; a system error is what it meant
		logx.WithContext(ctx).Errorf("[saba|settle|u=%s] idempotency lookup failed refId=%s: %v", account, transferNo, err)
		return systemErr()
	}
	if existing != nil {
		return SettleEntResp{Status: StatusSuccess}
	}
	orig, err := ords(sc).ByTransID(ctx, account, transferNo)
	if err != nil {
		logx.WithContext(ctx).Errorf("[saba|settle|u=%s] original order lookup failed refId=%s: %v", account, transferNo, err)
		return systemErr()
	}
	if orig == nil {
		// Retryable on purpose: a miss may be the cache, not a missing ticket.
		logx.WithContext(ctx).Errorf("[saba|settle|u=%s] original order not found refId=%s", account, transferNo)
		return systemErr()
	}
	betAmount := money.ToYuan(orig.Amount)

	rsp, err := sc.Flow.Settle(ctx, walletflow.SettleIn{VenCode: venCode, Username: account, GameKey: orig.GameID, OrderKey: transferNo, Payout: msg.CreditAmount})
	if err != nil {
		if errors.Is(err, wallet.ErrInvalidOrderStatus) {
			// Already settled (by the sweeper, or by an attempt whose cache write failed): success. The legacy code sent an empty
			// body here, though it logged "treat as success".
			logx.WithContext(ctx).Infof("[saba|settle|u=%s] order already settled refId=%s credit=%.2f", account, transferNo, msg.CreditAmount)
			return SettleEntResp{Status: StatusSuccess}
		}
		logx.WithContext(ctx).Errorf("[saba|settle|u=%s] SettleOrder failed refId=%s: %v", account, transferNo, err)
		trackOrder(ctx, sc, account, transferNo, creditKey, req, "SettleOrder failed: "+err.Error())
		return systemErr()
	}
	resp := SettleEntResp{Status: StatusSuccess}
	ords(sc).Save(ctx, &orders.Info{
		TransId: creditKey, OrderID: creditKey, UserID: account, RoundID: creditKey, GameID: orig.GameID, Amount: roundMinor(msg.CreditAmount), TransType: "settle",
		BalanceNew: rsp.Minor, IntTransId: sc.ID.String(), WalletLogId: strconv.FormatInt(rsp.OrderID, 10), Status: 3, CreateTime: time.Now(),
	}, req, resp, "")
	if cvErr := sc.Flow.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: venCode, Username: account, GameKey: orig.GameID, OrderKey: transferNo, Valid: betAmount}); cvErr != nil {
		logx.WithContext(ctx).Infof("[saba|settle|u=%s] ConfirmValid failed refId=%s: %v", account, transferNo, cvErr)
	}
	return resp
}

func CancelBetEnt(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg CancelBetEntMessage
	if !message(req, &msg) {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	return locked(ctx, sc, account, func(ctx context.Context) any {
		// One cancel per request, keyed by refId and txIds.
		ids := make([]string, 0, len(msg.TxIDs))
		for _, id := range msg.TxIDs {
			ids = append(ids, strconv.FormatInt(id, 10))
		}
		cancelKey := "cancelent_" + msg.RefID + "_" + strings.Join(ids, ",")
		done, err := opDone(ctx, sc, account, cancelKey)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|cancelbetent|u=%s] idempotency lookup failed refId=%s: %v", account, msg.RefID, err)
			return systemErr()
		}
		if done {
			return CancelBetEntResp{Status: StatusSuccess}
		}
		// The bet order lives under the ticket's refId, so that is what is cancelled (not the txId).
		orig, err := ords(sc).ByTransID(ctx, account, msg.RefID)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|cancelbetent|u=%s] original order lookup failed refId=%s: %v", account, msg.RefID, err)
			return systemErr()
		}
		if orig == nil {
			// PlaceBetEnt never debited: nothing to give back.
			logx.WithContext(ctx).Infof("[saba|cancelbetent|u=%s] no order to cancel refId=%s", account, msg.RefID)
			return CancelBetEntResp{Status: StatusSuccess}
		}
		rsp, err := sc.Flow.Cancel(ctx, walletflow.CancelIn{VenCode: venCode, Username: account, GameKey: orig.GameID, OrderKey: msg.RefID, Refund: msg.CreditAmount})
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|cancelbetent|u=%s] CancelOrder failed refId=%s: %v", account, msg.RefID, err)
			trackOrder(ctx, sc, account, orig.RoundID, msg.RefID, req, "CancelOrder failed: "+err.Error())
			return systemErr()
		}
		markOpDone(ctx, sc, req, account, cancelKey, orig.GameID, rsp.Yuan)
		return CancelBetEntResp{Status: StatusSuccess}
	})
}

func GetTicketInfo(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg GetTicketInfoMessage
	if !message(req, &msg) || msg.UserID == "" || msg.RefID == "" {
		return paramIncorrect()
	}
	key := msg.RefID
	account := loginName(ctx, sc, msg.UserID)

	// The original bet order: its amount is the actual stake that was deducted.
	orig, err := ords(sc).ByTransID(ctx, account, key)
	if err != nil {
		logx.WithContext(ctx).Errorf("[saba|getticketinfo|u=%s] order lookup failed refId=%s: %v", account, key, err)
		return tryLater()
	}
	if orig == nil {
		return StatusResp{Status: StatusNoSuchTicket, Msg: "No Such Ticket"}
	}
	list, _ := ords(sc).List(ctx, account)
	marker := func(m string) *orders.Info {
		for _, o := range list {
			if o != nil && o.TransId == m {
				return o
			}
		}
		return nil
	}
	status := TicketStatusRunning
	var settled *orders.Info // set when the ticket has a win or lose result
	switch {
	case marker("void_"+key) != nil:
		status = TicketStatusVoid
	case marker("won_"+key) != nil:
		status, settled = TicketStatusWon, marker("won_"+key)
	case marker("lose_"+key) != nil:
		status, settled = TicketStatusLose, marker("lose_"+key)
	case marker("draw_"+key) != nil:
		status, settled = TicketStatusDraw, marker("draw_"+key)
	case marker("half_won_"+key) != nil:
		status, settled = TicketStatusHalfWon, marker("half_won_"+key)
	case marker("half_lose_"+key) != nil:
		status, settled = TicketStatusHalfLose, marker("half_lose_"+key)
	case marker("refund_"+key) != nil:
		status = TicketStatusRefund
	case marker("reject_"+key) != nil:
		status = TicketStatusReject
	}
	// winlostAmount excludes the stake: 0 while running and for void, refund and reject, else the credit paid at settlement less the
	// stake, subtracted in minor units first so float rounding cannot creep in.
	var winlost float64
	if settled != nil {
		winlost = money.ToYuan(settled.Amount - orig.Amount)
	}
	return GetTicketInfoResp{Status: StatusSuccess, Msg: "Success", TicketStatus: status, ActualStake: money.ToYuan(orig.Amount), WinlostAmount: winlost}
}

// ---- adjustbalance --------------------------------------------------------------------------------

func AdjustBalance(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	req, refused := begin(ctx, sc, body)
	if refused != nil {
		return refused
	}
	var msg AdjustBalanceMessage
	if !message(req, &msg) {
		return paramIncorrect()
	}
	account := loginName(ctx, sc, msg.UserID)
	transferNo := msg.RefID

	return locked(ctx, sc, account, func(ctx context.Context) any {
		// Two steps (a debit order, then a settle). Each is tracked, so a retry after a partial failure resumes where it stopped
		// instead of failing on a duplicate CreateOrder.
		adjustKey := "adjust_" + msg.OperationID + "_" + transferNo
		adjustBetKey := "adjustbet_" + msg.OperationID + "_" + transferNo
		adjDone, err := opDone(ctx, sc, account, adjustKey)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|adjust|u=%s] idempotency lookup failed refId=%s: %v", account, transferNo, err)
			return systemErr()
		}
		if adjDone {
			return StatusResp{Status: StatusSuccess}
		}
		betMade, err := opDone(ctx, sc, account, adjustBetKey)
		if err != nil {
			logx.WithContext(ctx).Errorf("[saba|adjust|u=%s] idempotency lookup failed refId=%s: %v", account, transferNo, err)
			return systemErr()
		}
		if !betMade {
			_, err := sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: venCode, Username: account, GameKey: "lobby", OrderKey: transferNo, RoundNo: transferNo, Amount: msg.BalanceInfo.DebitAmount, At: time.Now()})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|saba|u=%s|k=%s] Debit CreateOrder failed txn=%s: %v", account, transferNo, transferNo, err)
				trackOrder(ctx, sc, account, transferNo, transferNo, req, "CreateOrder failed: "+fmt.Sprintf("%v", err))
				if walletflow.IsInsufficientBalance(err) || strings.Contains(err.Error(), "insufficient balance") {
					return StatusResp{Status: StatusInsufficientFunds, Msg: "Player Has Insufficient Funds"}
				}
				return tryLater()
			}
			markOpDone(ctx, sc, req, account, adjustBetKey, "lobby", 0)
		}
		_, err = sc.Flow.Settle(ctx, walletflow.SettleIn{VenCode: venCode, Username: account, GameKey: "lobby", OrderKey: transferNo, Payout: msg.BalanceInfo.CreditAmount})
		if err != nil {
			if errors.Is(err, wallet.ErrInvalidOrderStatus) {
				// Already settled (by the sweeper, or by an attempt whose cache write failed): success.
				logx.WithContext(ctx).Infof("[saba|settle|u=%s] order already settled refId=%s credit=%.2f", account, transferNo, msg.BalanceInfo.CreditAmount)
				markOpDone(ctx, sc, req, account, adjustKey, "lobby", 0)
				return StatusResp{Status: StatusSuccess}
			}
			logx.WithContext(ctx).Errorf("[saba|settle|u=%s] SettleOrder failed refId=%s: %v", account, transferNo, err)
			trackOrder(ctx, sc, account, transferNo, transferNo, req, "SettleOrder failed: "+err.Error())
			return systemErr()
		}
		markOpDone(ctx, sc, req, account, adjustKey, "lobby", 0)
		return StatusResp{Status: StatusSuccess}
	})
}
