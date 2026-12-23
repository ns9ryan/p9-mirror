// Package tcg holds the logic behind TC-Gaming's wallet callback. TCG posts every method to one URL; the form carries
// "params" (DES-ECB encrypted JSON) and "sign" (sha256 of params + sign key), and the method is a field of the decrypted
// JSON: sgb balance, db debit, cr credit, rsv reserve, crsv confirm reserve, cnrsv cancel reserve, scs check status.
//
// Every answer is HTTP 200 JSON {status, error_desc, ...}: status 0 success, 1 failure. A batch stops at the first failed
// transaction and answers it with the balances of the ones before. A transaction is recorded under its ref_no (a
// confirm/cancel under "<ref_no>:confirm" / ":cancel"); a repeat is answered with the balance its first answer left.
package tcg

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vtcg "oa.98ent.com/p9/game-connector/pkg/vendors/tcg"

	"github.com/zeromicro/go-zero/core/logx"
)

// A Transaction is one entry of a debit, credit or reserve call.
type transaction struct {
	RefNo    string  `json:"ref_no"`
	Username string  `json:"username"`
	Amount   float64 `json:"amount"`
	TxType   string  `json:"tx_type,omitempty"`
	Remarks  string  `json:"remarks,omitempty"`
}

// A reservationDetail is one entry of a confirm or cancel reserve call.
type reservationDetail struct {
	Amount   float64 `json:"amount"`
	RefNo    string  `json:"ref_no"`
	Username string  `json:"username"`
}

// A transactionInfo is one entry of a check transaction status call.
type transactionInfo struct {
	Amount   float64 `json:"amount"`
	RefNo    string  `json:"ref_no"`
	Username string  `json:"username"`
}

type balanceReq struct {
	Username    string `json:"username"`
	ProductType int    `json:"product_type"`
}

type txnBatchReq struct {
	ProductType  int           `json:"product_type"`
	Transactions []transaction `json:"transactions"`
}

type reserveActionReq struct {
	ProductType        int                 `json:"product_type"`
	ReservationDetails []reservationDetail `json:"reservation_details"`
}

type statusCheckReq struct {
	ProductType        int               `json:"product_type"`
	TransactionDetails []transactionInfo `json:"transaction_details"`
}

type statusResp struct {
	Status    int     `json:"status"`
	ErrorDesc string  `json:"error_desc,omitempty"`
	Balance   float64 `json:"balance,omitempty"`
}

type balanceInfo struct {
	Username string  `json:"username"`
	Balance  float64 `json:"balance"`
}

type batchResp struct {
	Status      int           `json:"status"`
	ErrorDesc   string        `json:"error_desc,omitempty"`
	BalanceInfo []balanceInfo `json:"balance_info,omitempty"`
}

type queryResult struct {
	RefNo       string `json:"ref_no"`
	TransStatus string `json:"trans_status"`
}

type statusCheckResp struct {
	Status      int           `json:"status"`
	ErrorDesc   string        `json:"error_desc,omitempty"`
	QueryResult []queryResult `json:"query_result,omitempty"`
}

var invalid any = statusResp{Status: 1, ErrorDesc: "invalid request"}

// Dispatch verifies and decrypts the call, then serves the method inside it.
func Dispatch(ctx context.Context, sc *svc.ServiceContext, req *types.TcgReq) any {
	l := logx.WithContext(ctx)
	cfg, err := vendorcfg.Load[vtcg.Config](ctx, sc.VendorCfg, vtcg.Code)
	if err != nil {
		l.Errorf("[cb|tcg] config unavailable, request refused: %v", err)
		return invalid
	}
	if req.Params == "" || req.Sign == "" {
		l.Errorf("[cb|tcg] missing params/sign")
		return invalid
	}
	if !vtcg.SignOK(req.Sign, req.Params, cfg.MerchantSignKey) {
		l.Errorf("[cb|tcg] sign verification failed")
		return invalid
	}
	plain, err := vtcg.DecryptECB([]byte(cfg.MerchantDesKey), req.Params)
	if err != nil {
		l.Errorf("[cb|tcg] decrypt params failed: %v", err)
		return invalid
	}
	l.Infof("[cb|tcg] params=%s", plain)
	var peek struct {
		Method string `json:"method"`
	}
	_ = json.Unmarshal(plain, &peek)

	c := &call{sc: sc, cfg: cfg, plain: plain}
	switch peek.Method {
	case "sgb":
		return c.balance(ctx)
	case "db":
		return c.direct(ctx, false)
	case "cr":
		return c.direct(ctx, true)
	case "rsv":
		return c.reserve(ctx)
	case "crsv":
		return c.reserveAction(ctx, "confirm")
	case "cnrsv":
		return c.reserveAction(ctx, "cancel")
	case "scs":
		return c.checkStatus(ctx)
	default:
		l.Infof("[cb|tcg] unknown method=%q", peek.Method)
		return statusResp{Status: 1, ErrorDesc: "unknown method"}
	}
}

// call is one verified request.
type call struct {
	sc    *svc.ServiceContext
	cfg   vtcg.Config
	plain []byte
}

func (c *call) account(username string) string { return c.cfg.StripPrefix(username) }

// replay is the balance of a transaction already processed.
func replay(existing *orders.Info) float64 { return money.ToYuan(existing.BalanceNew) }

// once runs fn under the player's lock unless ref was already answered (before or while waiting for the lock). It returns
// the balance of the answer, or ok=false when the transaction failed.
func (c *call) once(ctx context.Context, account, ref string, fn func(ctx context.Context) (float64, bool)) (float64, bool) {
	f := c.sc.Flow
	if existing, _ := f.Orders().ByTransID(ctx, account, ref); existing != nil {
		return replay(existing), true
	}
	var bal float64
	var ok bool
	err := f.WithUser(ctx, walletflow.ParseUsername(account), func(ctx context.Context) error {
		if existing, _ := f.Orders().ByTransID(ctx, account, ref); existing != nil {
			bal, ok = replay(existing), true
			return nil
		}
		bal, ok = fn(ctx)
		return nil
	})
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|tcg|u=%s|k=%s] lock failed: %v", account, ref, err)
		return 0, false
	}
	return bal, ok
}

// failed records a failed wallet call in the audit table only.
func (c *call) failed(ctx context.Context, account, ref, transID string, req any, reason string) {
	c.sc.Flow.Orders().Failed(ctx, &orders.Info{UserID: account, RoundID: ref, TransId: transID, IntTransId: c.sc.ID.String(), CreateTime: time.Now()}, req, reason)
}

// balance (sgb) answers the player's balance.
func (c *call) balance(ctx context.Context) any {
	var req balanceReq
	if err := json.Unmarshal(c.plain, &req); err != nil {
		return invalid
	}
	account := c.account(req.Username)
	logx.WithContext(ctx).Infof("[cb|tcg|u=%s] processing method=sgb", account)
	bal, err := c.sc.Flow.BalanceOf(ctx, vtcg.Code, account, c.cfg.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|tcg|u=%s] balance failed: %v", account, err)
		return statusResp{Status: 1, ErrorDesc: "member not found"}
	}
	return statusResp{Status: 0, Balance: bal.Yuan}
}

// direct (db / cr) moves money for each transaction with no bet to settle against.
func (c *call) direct(ctx context.Context, isCredit bool) any {
	var req txnBatchReq
	if err := json.Unmarshal(c.plain, &req); err != nil {
		return batchResp{Status: 1, ErrorDesc: "invalid request"}
	}
	gameKey := strconv.Itoa(req.ProductType)
	balances := make([]balanceInfo, 0, len(req.Transactions))
	method, desc := "db", "debit failed"
	if isCredit {
		method, desc = "cr", "credit failed"
	}
	for _, txn := range req.Transactions {
		logx.WithContext(ctx).Infof("[cb|tcg|u=%s|k=%s] processing method=%s amount=%.2f", c.account(txn.Username), txn.RefNo, method, txn.Amount)
		bal, ok := c.processDirect(ctx, gameKey, txn, isCredit)
		if !ok {
			return batchResp{Status: 1, ErrorDesc: desc, BalanceInfo: balances}
		}
		balances = append(balances, balanceInfo{Username: txn.Username, Balance: bal})
	}
	return batchResp{Status: 0, BalanceInfo: balances}
}

func (c *call) processDirect(ctx context.Context, gameKey string, txn transaction, isCredit bool) (float64, bool) {
	account := c.account(txn.Username)
	return c.once(ctx, account, txn.RefNo, func(ctx context.Context) (float64, bool) {
		f := c.sc.Flow
		amount := txn.Amount
		if amount < 0 {
			amount = -amount
		}
		signed, transType := amount, "credit"
		if !isCredit {
			signed, transType = -amount, "debit"
		}
		settled, err := f.Direct(ctx, walletflow.DirectIn{
			VenCode: vtcg.Code, Username: account, GameKey: gameKey, OrderKey: txn.RefNo, RoundNo: txn.RefNo, Currency: c.cfg.Currency, Amount: signed,
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|tcg|u=%s|k=%s] %s failed: %v", account, txn.RefNo, transType, err)
			c.failed(ctx, account, txn.RefNo, txn.RefNo, txn, transType+" failed: "+err.Error())
			return 0, false
		}
		now := time.Now()
		f.Orders().Save(ctx, &orders.Info{
			TransId: txn.RefNo, OrderID: txn.RefNo, UserID: account, RoundID: txn.RefNo, GameKey: gameKey, Amount: money.ToMinor(signed),
			Currency: c.cfg.Currency, TransType: transType, BalanceNew: settled.Minor, IntTransId: c.sc.ID.String(),
			WalletLogId: strconv.FormatInt(settled.OrderID, 10), Status: orders.StatusSettled, CreateTime: now, UpdateTime: now,
		}, txn, nil, "")
		// lottery: the protocol has no separate valid-bet field, so the valid amount is the stake (the debit leg)
		if !isCredit {
			if err := f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vtcg.Code, Username: account, GameKey: gameKey, OrderKey: txn.RefNo, Valid: amount}); err != nil {
				logx.WithContext(ctx).Infof("[cb|tcg|u=%s|k=%s] confirm valid failed (ignored): %v", account, txn.RefNo, err)
			}
		}
		return settled.Yuan, true
	})
}

// reserve (rsv) holds a stake as an open bet: the hold debits now, and crsv / cnrsv finish it.
func (c *call) reserve(ctx context.Context) any {
	var req txnBatchReq
	if err := json.Unmarshal(c.plain, &req); err != nil {
		return batchResp{Status: 1, ErrorDesc: "invalid request"}
	}
	f := c.sc.Flow
	gameKey := strconv.Itoa(req.ProductType)
	balances := make([]balanceInfo, 0, len(req.Transactions))
	for _, txn := range req.Transactions {
		account := c.account(txn.Username)
		logx.WithContext(ctx).Infof("[cb|tcg|u=%s|k=%s] processing method=rsv amount=%.2f", account, txn.RefNo, txn.Amount)
		bal, ok := c.once(ctx, account, txn.RefNo, func(ctx context.Context) (float64, bool) {
			created, err := f.Bet(ctx, walletflow.BetIn{
				VenCode: vtcg.Code, Username: account, GameKey: gameKey, OrderKey: txn.RefNo, RoundNo: txn.RefNo, Currency: c.cfg.Currency, Amount: txn.Amount,
			})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|tcg|u=%s|k=%s] reserve create order failed: %v", account, txn.RefNo, err)
				c.failed(ctx, account, txn.RefNo, txn.RefNo, txn, "CreateOrder failed: "+err.Error())
				return 0, false
			}
			now := time.Now()
			f.Orders().Save(ctx, &orders.Info{
				TransId: txn.RefNo, OrderID: txn.RefNo, UserID: account, RoundID: txn.RefNo, GameKey: gameKey, Amount: money.ToMinor(-txn.Amount),
				Currency: c.cfg.Currency, TransType: "reserve", BalanceNew: created.Minor, IntTransId: c.sc.ID.String(),
				WalletLogId: strconv.FormatInt(created.OrderID, 10), Status: orders.StatusOpen, CreateTime: now, UpdateTime: now,
			}, txn, nil, "")
			return created.Yuan, true
		})
		if !ok {
			return batchResp{Status: 1, ErrorDesc: "reserve failed", BalanceInfo: balances}
		}
		balances = append(balances, balanceInfo{Username: txn.Username, Balance: bal})
	}
	return batchResp{Status: 0, BalanceInfo: balances}
}

// reserveAction (crsv / cnrsv) finishes a held reservation: confirm settles the order at 0 (the debit happened at reserve),
// cancel refunds the held amount.
func (c *call) reserveAction(ctx context.Context, action string) any {
	var req reserveActionReq
	if err := json.Unmarshal(c.plain, &req); err != nil {
		return batchResp{Status: 1, ErrorDesc: "invalid request"}
	}
	f := c.sc.Flow
	gameKey := strconv.Itoa(req.ProductType)
	balances := make([]balanceInfo, 0, len(req.ReservationDetails))
	for _, d := range req.ReservationDetails {
		account := c.account(d.Username)
		transID := d.RefNo + ":" + action
		logx.WithContext(ctx).Infof("[cb|tcg|u=%s|k=%s] processing method=%s amount=%.2f", account, d.RefNo, action, d.Amount)
		bal, ok := c.once(ctx, account, transID, func(ctx context.Context) (float64, bool) {
			var result *walletflow.Balance
			var err error
			status := orders.StatusSettled
			if action == "confirm" {
				result, err = f.Settle(ctx, walletflow.SettleIn{VenCode: vtcg.Code, Username: account, GameKey: gameKey, OrderKey: d.RefNo, Currency: c.cfg.Currency, Payout: 0})
				if err == nil {
					// lottery: the valid amount is the stake held at reserve
					if cvErr := f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vtcg.Code, Username: account, GameKey: gameKey, OrderKey: d.RefNo, Valid: d.Amount}); cvErr != nil {
						logx.WithContext(ctx).Infof("[cb|tcg|u=%s|k=%s] confirm valid failed (ignored): %v", account, d.RefNo, cvErr)
					}
				}
			} else {
				status = orders.StatusCancelled
				result, err = f.Cancel(ctx, walletflow.CancelIn{VenCode: vtcg.Code, Username: account, GameKey: gameKey, OrderKey: d.RefNo, Currency: c.cfg.Currency, Refund: d.Amount})
			}
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|tcg|u=%s|k=%s] %s reserve failed: %v", account, d.RefNo, action, err)
				c.failed(ctx, account, d.RefNo, transID, d, action+" failed: "+err.Error())
				return 0, false
			}
			now := time.Now()
			f.Orders().Save(ctx, &orders.Info{
				TransId: transID, OrderID: d.RefNo, UserID: account, RoundID: d.RefNo, GameKey: gameKey, Amount: money.ToMinor(d.Amount),
				Currency: c.cfg.Currency, TransType: action + "_reserve", BalanceNew: result.Minor, IntTransId: c.sc.ID.String(),
				WalletLogId: strconv.FormatInt(result.OrderID, 10), Status: status, CreateTime: now, UpdateTime: now,
			}, d, nil, "")
			return result.Yuan, true
		})
		if !ok {
			return batchResp{Status: 1, ErrorDesc: action + " failed", BalanceInfo: balances}
		}
		balances = append(balances, balanceInfo{Username: d.Username, Balance: bal})
	}
	return batchResp{Status: 0, BalanceInfo: balances}
}

// checkStatus (scs) reports what became of earlier transactions, by ref_no: TCG asks after a network timeout.
func (c *call) checkStatus(ctx context.Context) any {
	var req statusCheckReq
	if err := json.Unmarshal(c.plain, &req); err != nil {
		return statusCheckResp{Status: 1, ErrorDesc: "invalid request"}
	}
	results := make([]queryResult, 0, len(req.TransactionDetails))
	for _, d := range req.TransactionDetails {
		account := c.account(d.Username)
		logx.WithContext(ctx).Infof("[cb|tcg|u=%s|k=%s] processing method=scs", account, d.RefNo)
		status := "NOT_FOUND"
		if order, _ := c.sc.Flow.Orders().ByTransID(ctx, account, d.RefNo); order != nil {
			switch order.Status {
			case orders.StatusOpen:
				status = "PENDING"
			case orders.StatusCancelled:
				status = "FAILED"
			case orders.StatusSettled:
				status = "SUCCESS"
			default:
				status = "UNKNOWN"
			}
		}
		results = append(results, queryResult{RefNo: d.RefNo, TransStatus: status})
	}
	return statusCheckResp{Status: 0, QueryResult: results}
}

// BadBody is what a request that cannot be read gets.
var BadBody any = invalid
