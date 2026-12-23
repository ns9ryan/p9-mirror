// Package spadegaming holds the logic behind SpadeGaming's one-wallet callback: getBalance and transfer.
//
// transfer type 1 is a bet (the order named by transferId), 4 pays it out (referenceId names the bet; payouts add up),
// 2 cancels it, 7 is a bonus (a bet of 0 settled at once). A transfer is identified by its transferId: the order list
// keeps one record per transfer under it, and a transfer that comes again gets the balance that first answer left.
// Every answer is HTTP 200 JSON signed with the Digest header (see api/vendors/spadegaming.api).
package spadegaming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vsp "oa.98ent.com/p9/game-connector/pkg/vendors/spadegaming"

	"github.com/zeromicro/go-zero/core/logx"
)

// SpadeGaming answer codes.
const (
	codeOK              = 0
	codeSysErr          = 1
	codeInvalidReq      = 2
	codeForbidden       = 104
	codeMissingParam    = 105
	codeBadParam        = 106
	codeRelatedNotFound = 109
	codeInvalidFormat   = 118
	codeAcctNotFound    = 50100
	codeInsufficient    = 50110
	codeCurrencyInvalid = 50112
)

// transfer types
const (
	typeBet    = 1
	typeCancel = 2
	typePayout = 4
	typeBonus  = 7
)

type acctInfo struct {
	AcctID   string  `json:"acctId"`
	Currency string  `json:"currency"`
	Balance  float64 `json:"balance"`
}

type rsp struct {
	SerialNo     string    `json:"serialNo"`
	Code         int       `json:"code"`
	Msg          string    `json:"msg"`
	MerchantCode string    `json:"merchantCode"`
	AcctInfo     *acctInfo `json:"acctInfo,omitempty"`
	TransferID   string    `json:"transferId,omitempty"`
	MerchantTxID string    `json:"merchantTxId,omitempty"`
	AcctID       string    `json:"acctId,omitempty"`
	Balance      *float64  `json:"balance,omitempty"`
}

type transferReq struct {
	TransferID  string  `json:"transferId"`
	AcctID      string  `json:"acctId"`
	Currency    string  `json:"currency"`
	Amount      float64 `json:"amount"`
	Type        int     `json:"type"`
	GameCode    string  `json:"gameCode"`
	TicketID    string  `json:"ticketId"`
	ReferenceID string  `json:"referenceId"`
}

// BadBody is what a request that cannot be read gets (unsigned: there is no secret to sign with yet).
var BadBody any = vendorhttp.Raw{Code: http.StatusOK, ContentType: "application/json", Body: []byte(`{"code":118,"msg":"Invalid Format"}`)}

type call struct {
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	cfg vsp.Config
	api string
}

// send signs and writes an answer.
func (c *call) send(r rsp) any {
	r.MerchantCode = c.cfg.MerchantCode
	if r.Msg == "" && r.Code == codeOK {
		r.Msg = "success"
	}
	body, _ := json.Marshal(r)
	return vendorhttp.Raw{Code: http.StatusOK, ContentType: "application/json", Body: body,
		Header: map[string]string{"API": c.api, "DataType": "JSON", "Digest": vsp.Digest(body, c.cfg.SecretKey)}}
}

func (c *call) fail(serial string, code int, msg string) any {
	return c.send(rsp{SerialNo: serial, Code: code, Msg: msg})
}

// Seamless is the one endpoint: it checks the merchant and digest and dispatches on the API header.
func Seamless(ctx context.Context, sc *svc.ServiceContext, _ *types.SpadegamingReq) any {
	cfg, err := vendorcfg.Load[vsp.Config](ctx, sc.VendorCfg, vsp.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|spadegaming] no config: %v", err)
		return BadBody
	}
	c := &call{sc: sc, f: sc.Flow, cfg: cfg, api: vendorhttp.Header(ctx, "API")}
	if strings.Contains(strings.ToLower(vendorhttp.Header(ctx, "Content-Encoding")), "gzip") {
		return c.fail("", codeInvalidReq, "gzip is not supported")
	}
	body := vendorhttp.Body(ctx)
	var h struct {
		SerialNo     string `json:"serialNo"`
		MerchantCode string `json:"merchantCode"`
	}
	_ = json.Unmarshal(body, &h)
	if h.MerchantCode != cfg.MerchantCode || !cfg.DigestOK(body, vendorhttp.Header(ctx, "Digest")) {
		logx.WithContext(ctx).Infof("[cb|spadegaming|k=%s] digest/merchant check failed api=%s", h.SerialNo, c.api)
		return c.fail(h.SerialNo, codeForbidden, "Request Forbidden")
	}
	switch c.api {
	case "getBalance":
		return c.getBalance(ctx, body, h.SerialNo)
	case "transfer":
		return c.transfer(ctx, body, h.SerialNo)
	}
	return c.fail(h.SerialNo, codeInvalidReq, "Invalid Request")
}

func floorBal(yuan float64) float64 { return money.FloorBal(yuan, 4) }

func (c *call) getBalance(ctx context.Context, body []byte, serial string) any {
	var req struct {
		AcctID string `json:"acctId"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return c.fail(serial, codeInvalidFormat, "Invalid Format")
	}
	if req.AcctID == "" {
		return c.fail(serial, codeMissingParam, "Missing Parameters")
	}
	user := strings.ToLower(req.AcctID)
	b, err := c.f.BalanceOf(ctx, vsp.Code, user, vsp.FallbackCurrency)
	if err != nil || b.Code != int32(wallet.Code_SUCCESS) {
		logx.WithContext(ctx).Errorf("[cb|spadegaming|u=%s] getBalance failed: %v", user, err)
		return c.fail(serial, codeAcctNotFound, "Acct Not Found")
	}
	return c.send(rsp{SerialNo: serial, AcctInfo: &acctInfo{AcctID: req.AcctID, Currency: b.Currency, Balance: floorBal(b.Yuan)}})
}

// tx is one transfer in progress.
type tx struct {
	*call
	serial string
	req    *transferReq
	user   string
	ref    string // the bet's transferId: referenceId for a payout or cancel, the transferId itself otherwise
}

func (t *tx) ok(balance float64, orderID string) any {
	b := floorBal(balance)
	return t.send(rsp{SerialNo: t.serial, TransferID: t.req.TransferID, MerchantTxID: orderID, AcctID: t.req.AcctID, Balance: &b})
}

func (t *tx) tag() string { return fmt.Sprintf("[cb|spadegaming|u=%s|k=%s]", t.user, t.ref) }

// refusal is an answer decided before any money moves.
type refusal struct {
	code int
	msg  string
}

func (r refusal) Error() string { return r.msg }

func (c *call) transfer(ctx context.Context, body []byte, serial string) any {
	var req transferReq
	if err := json.Unmarshal(body, &req); err != nil {
		return c.fail(serial, codeInvalidFormat, "Invalid Format")
	}
	req.TransferID, req.AcctID = strings.TrimSpace(req.TransferID), strings.TrimSpace(req.AcctID)
	req.GameCode, req.ReferenceID = strings.TrimSpace(req.GameCode), strings.TrimSpace(req.ReferenceID)
	if req.TransferID == "" || req.AcctID == "" {
		return c.fail(serial, codeMissingParam, "Missing Parameters")
	}
	if req.Amount < 0 || (req.Type != typeBet && req.Type != typeCancel && req.Type != typePayout && req.Type != typeBonus) {
		return c.fail(serial, codeBadParam, "Invalid Parameters")
	}
	needRef := req.Type == typeCancel || req.Type == typePayout
	if (needRef && req.ReferenceID == "") || (!needRef && req.GameCode == "") {
		return c.fail(serial, codeMissingParam, "Missing Parameters")
	}
	t := &tx{call: c, serial: serial, req: &req, user: strings.ToLower(req.AcctID), ref: req.TransferID}
	if needRef {
		t.ref = req.ReferenceID
	}
	switch req.Type {
	case typeBet:
		return t.bet(ctx)
	case typePayout:
		return t.payout(ctx)
	case typeCancel:
		return t.cancel(ctx)
	}
	return t.bonus(ctx)
}

// event is the part every transfer shares: the transfer is the record, the bet it belongs to is the wallet order.
func (t *tx) event() callback.Event {
	r := t.req
	return callback.Event{Vendor: vsp.Code, Account: t.user, Key: r.TransferID, OrderKey: t.ref, RoundID: t.ref, RoundNo: r.TransferID,
		Currency: r.Currency, BalanceCcy: vsp.FallbackCurrency, ReadBalance: true, Request: t.req, FailRow: true}
}

// gate is what every transfer checks once the balance is read: the wallet answered, and in the request's currency.
func (t *tx) gate(bal walletflow.Balance) error {
	if bal.Code != int32(wallet.Code_SUCCESS) {
		return refusal{codeAcctNotFound, "Acct Not Found"}
	}
	if t.req.Currency != "" && !strings.EqualFold(t.req.Currency, bal.Currency) {
		return refusal{codeCurrencyInvalid, "Currency Invalid"}
	}
	return nil
}

// audit shapes the row as this vendor keeps it: the game on both columns, the currency the balance came in, its own type.
func audit(transType string) func(*orders.Info, callback.Result) {
	return func(row *orders.Info, res callback.Result) {
		row.GameID, row.Currency = row.GameKey, res.Before.Currency
		if transType != "" {
			row.TransType = transType
		}
	}
}

// answer turns what the Processor returned into the reply; failed names the answer for a wallet failure.
func (t *tx) answer(res callback.Result, err error, failed string) any {
	var rf refusal
	switch {
	case err == nil && res.Duplicate: // the balance the first answer left
		return t.ok(money.ToYuan(res.Row.BalanceNew), res.Row.WalletLogId)
	case err == nil:
		return t.ok(res.After.Yuan, res.Row.WalletLogId)
	case errors.As(err, &rf):
		return t.fail(t.serial, rf.code, rf.msg)
	case errors.Is(err, callback.ErrLock):
		return t.fail(t.serial, codeSysErr, "lock timeout")
	case errors.Is(err, callback.ErrNoPlayer):
		return t.fail(t.serial, codeAcctNotFound, "Acct Not Found")
	}
	return t.fail(t.serial, codeSysErr, failed)
}

func lessAmt(a, b float64) bool { return money.ToMinor(a) < money.ToMinor(b) }

func (t *tx) bet(ctx context.Context) any {
	r := t.req
	e := t.event()
	e.GameKey, e.Amount = r.GameCode, money.ToMinor(r.Amount)
	e.Audit = audit("")
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if err := t.gate(bal); err != nil {
			return callback.Fill{}, err
		}
		if t.sc.SpadeGaming.HasPendingCancel(ctx, t.user, r.TransferID) {
			logx.WithContext(ctx).Infof("%s bet refused: its cancel arrived first", t.tag())
			return callback.Fill{}, refusal{codeSysErr, "bet cancelled"}
		}
		if lessAmt(bal.Yuan, r.Amount) {
			return callback.Fill{}, refusal{codeInsufficient, "Insufficient Balance"}
		}
		return callback.Fill{}, nil
	}
	res, err := t.sc.Callback.Bet(ctx, e)
	if err != nil && (errors.Is(err, callback.ErrInsufficient) || strings.Contains(err.Error(), "insufficient balance")) {
		return t.fail(t.serial, codeInsufficient, "Insufficient Balance")
	}
	return t.answer(res, err, "bet failed")
}

// roundState is the bet's first record and the round's latest one.
func (t *tx) roundState(ctx context.Context) (orig, latest *orders.Info) {
	orig, _ = t.f.Orders().ByTransID(ctx, t.user, t.ref)
	if orig == nil {
		return nil, nil
	}
	if latest, _ = t.f.Orders().LastByRoundID(ctx, t.user, t.ref); latest == nil {
		latest = orig
	}
	return orig, latest
}

func invalidStatus(err error) bool {
	var be *wallet.BizError
	return errors.As(err, &be) && be.Code == wallet.Code_INVALID_ORDER_STATUS
}

func (t *tx) confirmValid(ctx context.Context, gameKey string, valid float64) {
	if err := t.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vsp.Code, Username: t.user, GameKey: gameKey, OrderKey: t.ref, Valid: valid, BetCap: valid}); err != nil {
		logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", t.tag(), err)
	}
}

// payout pays a bet out. Payouts add up: a payout on a bet that was already settled takes the earlier one back and
// settles the total.
func (t *tx) payout(ctx context.Context) any {
	r := t.req
	var settled, skipped bool
	var orig, latest *orders.Info
	e := t.event()
	e.Valid = nil
	e.FailRowUnless = func(err error) bool { return !settled && invalidStatus(err) } // answered as a success below
	e.Audit = func(row *orders.Info, res callback.Result) {
		audit("payout")(row, res)
		if skipped {
			row.WalletLogId = latest.WalletLogId
		}
	}
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if err := t.gate(bal); err != nil {
			return callback.Fill{}, err
		}
		if orig, latest = t.roundState(ctx); orig == nil {
			logx.WithContext(ctx).Errorf("%s payout for an unknown bet", t.tag())
			return callback.Fill{}, refusal{codeRelatedNotFound, "Related id not found"}
		}
		if latest.Status == orders.StatusCancelled {
			return callback.Fill{}, refusal{codeRelatedNotFound, "bet cancelled"}
		}
		settled = latest.Status == orders.StatusSettled
		var prev int64
		if settled {
			prev = latest.Amount
		}
		if settled && money.ToMinor(r.Amount) == 0 {
			skipped = true
			return callback.Fill{GameKey: orig.GameKey, Amount: &prev, Skip: true}, nil
		}
		total := prev + money.ToMinor(r.Amount)
		fill := callback.Fill{GameKey: orig.GameKey, Amount: &total}
		if settled {
			fill.Undo = &prev
		}
		return fill, nil
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if skipped {
			return
		}
		if vsp.IsFishing(orig.GameKey) {
			// a fishing bet's valid turnover comes from SpadeGaming's bet history, not from the stake (the type-1 amount is the buy-in):
			// the bet is queued, and the sweeper confirms the real betAmount once the ticket shows up
			if t.sc.SGFishing != nil {
				if err := t.sc.SGFishing.Enqueue(ctx, t.user, t.ref); err != nil {
					logx.WithContext(ctx).Infof("%s enqueue valid-bet failed: %v", t.tag(), err)
				}
			}
		} else {
			// a rollback resets the valid amount, so it is confirmed after every (re)settle; the stake is the turnover
			t.confirmValid(ctx, orig.GameKey, money.ToYuan(orig.Amount))
		}
	}
	res, err := t.sc.Callback.Settle(ctx, e)
	if err != nil && !settled && orig != nil && invalidStatus(err) {
		return t.ok(res.Before.Yuan, "")
	}
	return t.answer(res, err, "payout failed")
}

// cancel cancels a bet (taking its payout back first when it was paid). A cancel that comes before its bet is parked,
// and the bet is refused when it arrives.
func (t *tx) cancel(ctx context.Context) any {
	r := t.req
	var orig *orders.Info
	zero := int64(0)
	e := t.event()
	e.Valid = &zero
	e.Audit = audit("")
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if err := t.gate(bal); err != nil {
			return callback.Fill{}, err
		}
		var latest *orders.Info
		if orig, latest = t.roundState(ctx); orig == nil {
			_ = t.sc.SpadeGaming.MarkPendingCancel(ctx, t.user, t.ref, r.Amount, r.Currency)
			return callback.Fill{}, refusal{codeRelatedNotFound, "Related id not found"}
		}
		if latest.Status == orders.StatusCancelled {
			return callback.Fill{}, refusal{codeRelatedNotFound, "already cancelled"}
		}
		fill := callback.Fill{GameKey: orig.GameKey, Amount: &orig.Amount}
		if latest.Status == orders.StatusSettled {
			fill.Undo = &latest.Amount
		}
		return fill, nil
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if vsp.IsFishing(orig.GameKey) && t.sc.SGFishing != nil {
			_ = t.sc.SGFishing.Dequeue(ctx, t.user, t.ref) // cancelled: nothing left to confirm
		}
	}
	res, err := t.sc.Callback.Cancel(ctx, e)
	return t.answer(res, err, "cancel failed")
}

// bonus credits an amount with no stake: a bet of 0 settled at once, and a failure of the settle cancels the bet.
func (t *tx) bonus(ctx context.Context) any {
	r := t.req
	zero := int64(0)
	bet := t.event()
	bet.GameKey = r.GameCode
	bet.BeforeMoney = func(ctx context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		return callback.Fill{}, t.gate(bal)
	}
	settle := t.event()
	settle.GameKey, settle.Amount, settle.Valid = r.GameCode, money.ToMinor(r.Amount), &zero
	settle.Audit = audit("bonus")
	res, err := t.sc.Callback.Then(ctx, bet, settle, callback.CancelBet)
	return t.answer(res, err, "bonus failed")
}
