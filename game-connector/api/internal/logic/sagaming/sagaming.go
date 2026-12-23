// Package sagaming holds the logic behind SA Gaming's seamless wallet pushes (section 6): GetUserBalance, PlaceBet, PlayerWin,
// PlayerLost, PlaceBetCancel and BalanceAdjustment. Each push is a POST whose body is the URL-encoded, base64 DES-CBC
// ciphertext of a query string (iv = key); each answer is HTTP 200 with a plaintext XML <RequestResponse> {username, currency,
// amount (2 places), error}.
//
// error 0 is success; 1000 user not found, 1001 invalid currency, 1002 invalid amount, 1004 insufficient balance, 1005 general
// (also what a duplicate, or a push for something we never saw, answers: a no-op, with the untouched balance), 1006
// decryption error, 9999 system (an unknown adjustment type: ignored).
//
// A bet is an order under its txnid; the win or loss push carries its own txnid and finds the bet through the round (gameid).
// A repeated txnid is answered with the live balance.
package sagaming

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vsa "oa.98ent.com/p9/game-connector/pkg/vendors/sagaming"

	"github.com/zeromicro/go-zero/core/logx"
)

// SA Gaming's fund transfer error codes (section 6.6).
const (
	errSuccess         = 0
	errUserNotExist    = 1000
	errInvalidCurrency = 1001
	errInvalidAmount   = 1002
	errInsufficientBal = 1004
	errGeneral         = 1005
	errDecryption      = 1006
	errSystem          = 9999
)

// The BalanceAdjustment types.
const (
	adjustmentTypeRewards    = "1"
	adjustmentTypeSendGift   = "2"
	adjustmentTypeCancelGift = "3"
)

// WalletResponse is the plaintext XML body of every answer (section 6.3.3).
type WalletResponse struct {
	XMLName  xml.Name `xml:"RequestResponse"`
	Username string   `xml:"username"`
	Currency string   `xml:"currency"`
	Amount   string   `xml:"amount"`
	Error    int      `xml:"error"`
}

// XML is the body to send.
func (r WalletResponse) XML() []byte {
	b, _ := xml.Marshal(r)
	return b
}

func newWalletResponse(username, ccy string, amount float64, errCode int) WalletResponse {
	return WalletResponse{Username: username, Currency: ccy, Amount: fmt.Sprintf("%.2f", money.FloorBal(amount, 2)), Error: errCode}
}

// call is one push.
type call struct {
	ctx  context.Context
	sc   *svc.ServiceContext
	f    *walletflow.Flow
	vals url.Values
}

// decrypt reads the raw body (URL-encoded, base64 DES ciphertext), decrypts it and parses the query string inside.
func decrypt(ctx context.Context, sc *svc.ServiceContext, body []byte) (url.Values, bool) {
	cfg, err := vendorcfg.Load[vsa.Config](ctx, sc.VendorCfg, vsa.Code)
	if err != nil || len(cfg.EncryptKey) != 8 {
		logx.WithContext(ctx).Errorf("[cb|sagaming] config unavailable, request refused: %v", err)
		return nil, false
	}
	raw := strings.TrimSpace(string(body))
	unescaped, err := url.QueryUnescape(raw)
	if err != nil {
		unescaped = raw // an already decoded body is tolerated
	}
	plain, err := vsa.Decrypt([]byte(cfg.EncryptKey), unescaped)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|sagaming] decrypt request failed: %v", err)
		return nil, false
	}
	vals, err := url.ParseQuery(plain)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|sagaming] parse decrypted body failed: %v", err)
		return nil, false
	}
	return vals, true
}

func start(ctx context.Context, sc *svc.ServiceContext, body []byte) (*call, *WalletResponse) {
	vals, ok := decrypt(ctx, sc, body)
	if !ok {
		r := newWalletResponse("", "", 0, errDecryption)
		return nil, &r
	}
	return &call{ctx: ctx, sc: sc, f: sc.Flow, vals: vals}, nil
}

// username is the vendor's username in the canonical "user<id>" form (the launch uses the same form), so every push and the
// launch key records and locks on the same string whatever SA echoes back.
func (c *call) username() string {
	raw := c.vals.Get("username")
	if raw == "satest" { // temp SA sandbox test-account mapping, kept as the legacy gateway has it (remove once SA stops using it)
		return "user74549630"
	}
	id, _ := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(raw, "user")), 10, 64)
	return "user" + strconv.FormatInt(id, 10)
}

// resolveAccount reads the balance and the vendor-facing currency; exists=false means the account cannot be resolved at all.
func (c *call) resolveAccount(username, reqCcy string) (balance float64, vendorCcy string, exists bool) {
	bal, err := c.f.BalanceOf(c.ctx, vsa.Code, username, reqCcy)
	if err != nil {
		return 0, "", false
	}
	return bal.Yuan, bal.Currency, true
}

// currencyMatches reports whether the request currency fits the account's: the same, or the USD / USDT pair.
func currencyMatches(reqCcy, vendorCcy string) bool {
	_, err := currency.Resolve([]string{vendorCcy}, reqCcy)
	return err == nil
}

// duplicate answers a txnid already processed. The balance is read live, not off the record, which is a snapshot from the time
// of the first call.
func (c *call) duplicate(username, reqCcy string, errCode int) WalletResponse {
	balance, _, _ := c.resolveAccount(username, reqCcy)
	return newWalletResponse(username, reqCcy, balance, errCode)
}

func (c *call) failed(username, txnID, ccy, gameID, transType string, req any, reason string) {
	c.f.Orders().Failed(c.ctx, &orders.Info{
		TransId: txnID, OrderID: txnID, UserID: username, RoundID: gameID, GameID: gameID, Currency: ccy, TransType: transType,
		IntTransId: c.sc.ID.String(), CreateTime: time.Now(),
	}, req, reason)
}

// locked runs fn under the player's wallet lock; a lock that cannot be had answers general with the untouched balance.
// refusal is an answer a hook gives instead of moving money.
type refusal struct{ resp WalletResponse }

func (r refusal) Error() string { return "refused" }

// failFn answers a refused push and leaves its failure row; balance is what the reply shows.
type failFn func(code int, balance float64, reason string) WalletResponse

// precheck is what every push checks before the lock: the account exists and holds the currency. It leaves the balance in *bal.
func (c *call) precheck(username, ccy string, bal *float64, fail failFn) error {
	balance, vendorCcy, exists := c.resolveAccount(username, ccy)
	if !exists {
		logx.WithContext(c.ctx).Errorf("[cb|sagaming|u=%s] balance failed", username)
		return refusal{fail(errUserNotExist, 0, "account not found")}
	}
	*bal = balance
	if !currencyMatches(ccy, vendorCcy) {
		return refusal{fail(errInvalidCurrency, balance, "currency mismatch")}
	}
	return nil
}

// answer turns what the Processor returned into SA's reply. call names the wallet call in the failure row.
func (c *call) answer(err error, balance float64, call string, fail failFn) WalletResponse {
	var rf refusal
	switch {
	case errors.As(err, &rf):
		return rf.resp
	case errors.Is(err, callback.ErrNoPlayer):
		return fail(errUserNotExist, 0, "account not found")
	case errors.Is(err, callback.ErrLock):
		return fail(errGeneral, balance, "acquireLock failed: "+strings.TrimPrefix(err.Error(), callback.ErrLock.Error()+": "))
	}
	return fail(errGeneral, balance, call+" failed: "+callback.Reason(err))
}

func GetUserBalance(ctx context.Context, sc *svc.ServiceContext, body []byte) WalletResponse {
	c, deny := start(ctx, sc, body)
	if deny != nil {
		return *deny
	}
	username, ccy := c.username(), c.vals.Get("currency")
	if username == "" {
		return newWalletResponse(username, ccy, 0, errUserNotExist)
	}
	balance, vendorCcy, exists := c.resolveAccount(username, ccy)
	if !exists {
		logx.WithContext(ctx).Errorf("[cb|sagaming|u=%s] GetUserBalance failed", username)
		return newWalletResponse(username, ccy, 0, errUserNotExist)
	}
	if !currencyMatches(ccy, vendorCcy) {
		return newWalletResponse(username, ccy, balance, errInvalidCurrency)
	}
	return newWalletResponse(username, ccy, balance, errSuccess)
}

// betRequest is the decoded PlaceBet push, kept for the audit trail.
type betRequest struct {
	Username   string `json:"username"`
	Currency   string `json:"currency"`
	Amount     string `json:"amount"`
	TxnID      string `json:"txnid"`
	Timestamp  string `json:"timestamp"`
	IP         string `json:"ip"`
	GameType   string `json:"gametype"`
	Platform   string `json:"platform"`
	HostID     string `json:"hostid"`
	GameID     string `json:"gameid"`
	BetDetails struct {
		Details []struct {
			Type   int     `json:"type"`
			Amount float64 `json:"amount"`
		} `json:"details"`
	} `json:"betdetails"`
}

// PlaceBet takes the stake.
func PlaceBet(ctx context.Context, sc *svc.ServiceContext, body []byte) WalletResponse {
	c, deny := start(ctx, sc, body)
	if deny != nil {
		return *deny
	}
	v := c.vals
	req := betRequest{
		Username: c.username(), Currency: v.Get("currency"), Amount: v.Get("amount"), TxnID: v.Get("txnid"), Timestamp: v.Get("timestamp"),
		IP: v.Get("ip"), GameType: v.Get("gametype"), Platform: v.Get("platform"), HostID: v.Get("hostid"), GameID: v.Get("gameid"),
	}
	_ = json.Unmarshal([]byte(v.Get("betdetails")), &req.BetDetails) // best effort: only the audit trail needs it
	fail := func(code int, balance float64, reason string) WalletResponse {
		c.failed(req.Username, req.TxnID, req.Currency, req.GameID, "bet", req, reason)
		return newWalletResponse(req.Username, req.Currency, balance, code)
	}
	amount, err := strconv.ParseFloat(req.Amount, 64)
	if err != nil {
		return fail(errInvalidAmount, 0, fmt.Sprintf("invalid amount: %v", err))
	}
	var balance float64
	e := callback.Event{Vendor: vsa.Code, Account: req.Username, Key: req.TxnID, OrderKey: req.TxnID, RoundID: req.GameID, RoundNo: req.GameID,
		GameKey: req.HostID, Currency: req.Currency, Amount: money.ToMinor(amount), Request: req, FastDuplicate: true}
	e.BeforeLock = func(context.Context, callback.Event) error {
		if err := c.precheck(req.Username, req.Currency, &balance, fail); err != nil {
			return err
		}
		if balance < amount {
			return refusal{fail(errInsufficientBal, balance, "insufficient balance")}
		}
		return nil
	}
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.GameID, row.GameKey, row.Balance = req.GameID, "", money.ToMinor(balance)
	}
	e.Response = func(res callback.Result) any {
		return newWalletResponse(req.Username, req.Currency, res.After.Yuan, errSuccess)
	}
	res, err := sc.Callback.Bet(ctx, e)
	switch {
	case err != nil:
		return c.answer(err, balance, "CreateOrder", fail)
	case res.Duplicate:
		return c.duplicate(req.Username, req.Currency, errSuccess)
	}
	return res.Body.(WalletResponse)
}

func PlaceBetCancel(ctx context.Context, sc *svc.ServiceContext, body []byte) WalletResponse {
	c, deny := start(ctx, sc, body)
	if deny != nil {
		return *deny
	}
	v := c.vals
	username, ccy, txnID, gameID, hostID, reverseID := c.username(), v.Get("currency"), v.Get("txnid"), v.Get("gameid"), v.Get("hostid"), v.Get("txn_reverse_id")
	req := map[string]string{"username": username, "currency": ccy, "amount": v.Get("amount"), "txnid": txnID, "timestamp": v.Get("timestamp"),
		"gametype": v.Get("gametype"), "hostid": hostID, "gameid": gameID, "txn_reverse_id": reverseID, "retry": v.Get("retry"), "gamecancel": v.Get("gamecancel")}
	fail := func(code int, balance float64, reason string) WalletResponse {
		c.failed(username, txnID, ccy, gameID, "cancel", req, reason)
		return newWalletResponse(username, ccy, balance, code)
	}
	amount, err := strconv.ParseFloat(v.Get("amount"), 64)
	if err != nil {
		return fail(errInvalidAmount, 0, fmt.Sprintf("invalid amount: %v", err))
	}
	var balance float64
	e := callback.Event{Vendor: vsa.Code, Account: username, Key: txnID, OrderKey: reverseID, RoundID: gameID, GameKey: hostID, Currency: ccy,
		Amount: money.ToMinor(amount), Request: req, FastDuplicate: true}
	e.BeforeLock = func(context.Context, callback.Event) error { return c.precheck(username, ccy, &balance, fail) }
	e.Audit = func(row *orders.Info, _ callback.Result) { row.GameID, row.GameKey, row.Balance = gameID, "", 0 }
	e.Response = func(res callback.Result) any { return newWalletResponse(username, ccy, res.After.Yuan, errSuccess) }
	res, err := sc.Callback.Cancel(ctx, e)
	switch {
	case err != nil:
		return c.answer(err, balance, "CancelOrder", fail)
	case res.Duplicate:
		return c.duplicate(username, ccy, errGeneral) // a duplicate cancel needs no adjustment
	}
	return res.Body.(WalletResponse)
}

func BalanceAdjustment(ctx context.Context, sc *svc.ServiceContext, body []byte) WalletResponse {
	c, deny := start(ctx, sc, body)
	if deny != nil {
		return *deny
	}
	v := c.vals
	username, ccy, txnID, hostID := c.username(), v.Get("currency"), v.Get("txnid"), v.Get("hostid")
	adjType := v.Get("adjustmenttype")
	var details struct {
		RedemptionID int64 `json:"redemptionid,omitempty"`
		EventID      int64 `json:"eventid,omitempty"`
		GiftType     int   `json:"gifttype,omitempty"`
		CancelTxnID  int64 `json:"canceltxnid,omitempty"` // the vendor sends this as a bare number, not a string
	}
	_ = json.Unmarshal([]byte(v.Get("adjustmentdetails")), &details) // best effort
	req := map[string]any{"username": username, "currency": ccy, "amount": v.Get("amount"), "txnid": txnID, "timestamp": v.Get("timestamp"),
		"adjustmenttype": adjType, "adjustmenttime": v.Get("adjustmenttime"), "gametype": v.Get("gametype"), "hostid": hostID, "retry": v.Get("retry"),
		"adjustmentdetails": details}
	fail := func(code int, balance float64, reason string) WalletResponse {
		c.failed(username, txnID, ccy, txnID, "adjustment", req, reason)
		return newWalletResponse(username, ccy, balance, code)
	}
	amount, err := strconv.ParseFloat(v.Get("amount"), 64)
	if err != nil {
		return fail(errInvalidAmount, 0, fmt.Sprintf("invalid amount: %v", err))
	}
	var balance float64
	e := callback.Event{Vendor: vsa.Code, Account: username, Key: txnID, OrderKey: txnID, RoundNo: txnID, GameKey: hostID, Currency: ccy, Request: req, FastDuplicate: true}
	e.BeforeLock = func(context.Context, callback.Event) error {
		if err := c.precheck(username, ccy, &balance, fail); err != nil {
			return err
		}
		switch adjType {
		case adjustmentTypeRewards, adjustmentTypeSendGift, adjustmentTypeCancelGift:
			return nil
		}
		return refusal{newWalletResponse(username, ccy, balance, errSystem)}
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.GameID, row.GameKey, row.Amount, row.Balance, row.TransType, row.Status = v.Get("gametype"), hostID, money.ToMinor(amount), 0, "adjustment", orders.StatusOpen
		row.LastIntTransId = ""
		if res.Bet != nil {
			row.RoundID = res.Bet.RoundID
		}
	}
	e.Response = func(res callback.Result) any { return newWalletResponse(username, ccy, res.After.Yuan, errSuccess) }
	var res callback.Result
	switch adjType {
	case adjustmentTypeRewards:
		e.RoundID, e.Amount = txnID, money.ToMinor(amount)
		res, err = sc.Callback.Direct(ctx, e)
	case adjustmentTypeSendGift:
		e.RoundID, e.Amount = txnID, -money.ToMinor(amount)
		res, err = sc.Callback.Direct(ctx, e)
	default: // adjustmentTypeCancelGift
		cancelTxnID := strconv.FormatInt(details.CancelTxnID, 10)
		e.Amount, e.GameKey = money.ToMinor(amount), ""
		e.Find = func(ctx context.Context) *orders.Info {
			gift, _ := c.f.Orders().ByTransID(ctx, username, cancelTxnID)
			return gift
		}
		res, err = sc.Callback.Cancel(ctx, e)
		if errors.Is(err, callback.ErrNoBet) {
			return fail(errGeneral, balance, fmt.Sprintf("adjustment failed: original send-gift order not found: canceltxnid=%s", cancelTxnID))
		}
	}
	switch {
	case err != nil:
		return c.answer(err, balance, "adjustment", fail)
	case res.Duplicate:
		return c.duplicate(username, ccy, errGeneral) // a duplicate adjustment needs no adjustment
	}
	return res.Body.(WalletResponse)
}

func PlayerWin(ctx context.Context, sc *svc.ServiceContext, body []byte) WalletResponse {
	return settlePayout(ctx, sc, body, "settle_win")
}

// PlayerLost is the loss push (section 6.5.3).
func PlayerLost(ctx context.Context, sc *svc.ServiceContext, body []byte) WalletResponse {
	return settlePayout(ctx, sc, body, "settle_lost")
}

// settlePayout settles the bet placed for the round (gameid). A win and a loss share this path: SA sends the same flat shape
// and signals a loss by the empty amount. The push has its own txnid, distinct from the bet's, so the bet is found by the round.
func settlePayout(ctx context.Context, sc *svc.ServiceContext, body []byte, transType string) WalletResponse {
	c, deny := start(ctx, sc, body)
	if deny != nil {
		return *deny
	}
	v := c.vals
	username, ccy, txnID, gameID, hostID := c.username(), v.Get("currency"), v.Get("txnid"), v.Get("gameid"), v.Get("hostid")
	req := map[string]string{"username": username, "currency": ccy, "amount": v.Get("amount"), "rolling": v.Get("rolling"), "txnid": txnID,
		"timestamp": v.Get("timestamp"), "gametype": v.Get("gametype"), "Payouttime": v.Get("Payouttime"), "hostid": hostID, "gameid": gameID, "retry": v.Get("retry")}
	fail := func(code int, balance float64, reason string) WalletResponse {
		c.failed(username, txnID, ccy, gameID, transType, req, reason)
		return newWalletResponse(username, ccy, balance, code)
	}
	amount, _ := strconv.ParseFloat(v.Get("amount"), 64) // stays 0 on a loss (an empty string)
	rolling, _ := strconv.ParseFloat(v.Get("rolling"), 64)
	valid := money.ToMinor(rolling)
	var balance float64
	e := callback.Event{Vendor: vsa.Code, Account: username, Key: txnID, RoundID: gameID, GameKey: hostID, Currency: ccy, Amount: money.ToMinor(amount),
		Valid: &valid, Request: req, FastDuplicate: true}
	e.BeforeLock = func(context.Context, callback.Event) error { return c.precheck(username, ccy, &balance, fail) }
	e.Find = func(ctx context.Context) *orders.Info {
		bet, _ := c.f.Orders().LastByRoundID(ctx, username, gameID)
		return bet
	}
	e.Audit = func(row *orders.Info, _ callback.Result) {
		row.OrderID, row.GameID, row.GameKey, row.Amount, row.Balance, row.TransType, row.LastIntTransId = gameID, gameID, "", 0, 0, transType, ""
	}
	e.Response = func(res callback.Result) any { return newWalletResponse(username, ccy, res.After.Yuan, errSuccess) }
	res, err := sc.Callback.Settle(ctx, e)
	switch {
	case errors.Is(err, callback.ErrNoBet):
		logx.WithContext(ctx).Errorf("[cb|sagaming|u=%s|k=%s] %s no bet order for round=%s", username, txnID, transType, gameID)
		return fail(errGeneral, balance, "no matching bet order for round")
	case err != nil:
		return c.answer(err, balance, "SettleOrder", fail)
	case res.Duplicate:
		return c.duplicate(username, ccy, errGeneral) // a duplicate settle needs no adjustment
	}
	return res.Body.(WalletResponse)
}

func ReadError() WalletResponse { return newWalletResponse("", "", 0, errDecryption) }
