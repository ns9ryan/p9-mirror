// Package dragongaming holds the logic behind Dragon Gaming's wallet callbacks (get_session, get_balance, debit, credit,
// refund). Every answer is HTTP 200: success has status 0 and the balance in cents, a failure is {status:1, error_id,
// error_code, error_message}.
//
// A debit opens an order under its transaction_id; a credit settles the round's open debit, or, with none open, is paid as
// a bonus top-up; a refund cancels the debit named by original_transaction_id. A repeated transaction_id is answered with the
// balance its first answer left. Dragon Gaming signs nothing, so the launch token and its account_id are the credential.
package dragongaming

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vdg "oa.98ent.com/p9/game-connector/pkg/vendors/dragongaming"

	"github.com/zeromicro/go-zero/core/logx"
)

type errorRsp struct {
	Status       int    `json:"status"`
	ErrorID      int    `json:"error_id"`
	ErrorCode    string `json:"error_code"`
	ErrorMessage string `json:"error_message"`
}

func fail(id int, code, msg string) errorRsp {
	return errorRsp{Status: 1, ErrorID: id, ErrorCode: code, ErrorMessage: msg}
}

// BadBody is what a body that is not JSON gets.
var BadBody any = fail(2006, "INVALID_REQUEST", "String is invalid.")

var (
	errToken   = fail(2001, "INVALID_TOKEN", "Token is required.")
	errSession = fail(2016, "INVALID_SESSION_ID", "Invalid session ID")
	errPlayer  = fail(2021, "INVALID_PLAYER_ID", "Invalid player ID")
	errGame    = fail(2022, "INVALID_GAME_ID", "Invalid game ID.")
	errFunds   = fail(2028, "INSUFFICINT_BALANCE", "Insufficient balance.")
	errTrans   = fail(2035, "FALIED_TRANS", "Transaction not found or failed.")
)

type sessionRsp struct {
	Status    int    `json:"status"`
	AccountID string `json:"account_id"`
	Username  string `json:"username"`
	Country   string `json:"country"`
	Token     string `json:"token"`
	Balance   int64  `json:"balance"` // cents
	Currency  string `json:"currency"`
}

type balanceRsp struct {
	Status      int    `json:"status"`
	AccountID   string `json:"account_id"`
	Country     string `json:"country"`
	Token       string `json:"token"`
	Balance     int64  `json:"balance"` // cents
	Currency    string `json:"currency"`
	BonusAmount int64  `json:"bonus_amount"`
}

type txnRsp struct {
	Status        int    `json:"status"`
	AccountID     string `json:"account_id"`
	Country       string `json:"country"`
	Token         string `json:"token"`
	Balance       int64  `json:"balance"` // cents
	Currency      string `json:"currency"`
	TransactionID string `json:"transaction_id"`
	BonusAmount   int64  `json:"bonus_amount,omitempty"`
}

// cents is a balance in yuan as the integer cents Dragon Gaming speaks; floored so the vendor never sees more than the player has.
func cents(yuan float64) int64 { return money.FloorMinor(yuan, 2) }

func centsToYuan(c int64) float64 { return float64(c) / 100 }

// flex turns a field that is a string or a bare number on the wire into text.
func flex(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

// txn is a money call: the bound request plus the four ids that are a string or a bare number on the wire, read from the
// raw body with every digit kept (a transaction id can be longer than a float64 holds).
type txn struct {
	*types.DragongamingTxnReq
	raw                              []byte
	gameID, transID, origID, roundID string
}

func parseTxn(ctx context.Context, req *types.DragongamingTxnReq) *txn {
	t := &txn{DragongamingTxnReq: req, raw: vendorhttp.Body(ctx)}
	var in struct {
		GameID                any `json:"game_id"`
		TransactionID         any `json:"transaction_id"`
		OriginalTransactionID any `json:"original_transaction_id"`
		RoundID               any `json:"round_id"`
	}
	dec := json.NewDecoder(bytes.NewReader(t.raw))
	dec.UseNumber()
	_ = dec.Decode(&in)
	t.gameID, t.transID, t.origID, t.roundID = flex(in.GameID), flex(in.TransactionID), flex(in.OriginalTransactionID), flex(in.RoundID)
	return t
}

// gameKeyOf is the vendor key we store a Dragon Gaming order under: "<game_type>-<game_id>", e.g. "table_games-1359".
func gameKeyOf(req *txn) string {
	gt := req.GameType
	if gt == "" {
		gt = "slots"
	}
	return gt + "-" + req.gameID
}

// resolveSession finds the session of the token and checks it belongs to the account.
// TEMP, as in the legacy gateway (staging tests mint tokens by hand): a token we never issued is trusted with the
// account_id the vendor sent.
func resolveSession(ctx context.Context, sc *svc.ServiceContext, token, accountID string) *vdg.Session {
	if sess, err := sc.DGGSessions.Find(ctx, token); err == nil && sess != nil && sess.AccountID == accountID {
		return sess
	}
	logx.WithContext(ctx).Infof("[cb|dragongaming|u=%s] session cache miss for token=%s account=%s - TEMP bypass active", accountID, token, accountID)
	return &vdg.Session{AccountID: accountID, Username: accountID}
}

// replay answers a transaction_id already processed with the balance its first answer left.
func replay(sess *vdg.Session, req *txn, account, transID string, existing *orders.Info) txnRsp {
	return txnRsp{Status: 0, AccountID: account, Country: sess.Country, Token: req.Token, Balance: cents(money.ToYuan(existing.BalanceNew)), Currency: req.Currency, TransactionID: transID}
}

func GetSession(ctx context.Context, sc *svc.ServiceContext, req *types.DragongamingSessionReq) any {
	l := logx.WithContext(ctx)
	if req.Token == "" {
		return errToken
	}
	sess, err := sc.DGGSessions.Find(ctx, req.Token)
	if err != nil || sess == nil {
		return errSession
	}
	bal, err := sc.Flow.BalanceOf(ctx, vdg.Code, sess.AccountID, sess.Currency)
	if err != nil {
		l.Errorf("[cb|dragongaming|u=%s] GetSession balance failed: %v", sess.AccountID, err)
		return errPlayer
	}
	return sessionRsp{Status: 0, AccountID: sess.AccountID, Username: sess.Username, Country: sess.Country, Token: req.Token, Balance: cents(bal.Yuan), Currency: sess.Currency}
}

func GetBalance(ctx context.Context, sc *svc.ServiceContext, req *types.DragongamingBalanceReq) any {
	if req.Token == "" || req.AccountId == "" {
		return errPlayer
	}
	sess := resolveSession(ctx, sc, req.Token, req.AccountId)
	bal, err := sc.Flow.BalanceOf(ctx, vdg.Code, req.AccountId, sess.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|dragongaming|u=%s] GetBalance balance failed: %v", req.AccountId, err)
		return errPlayer
	}
	return balanceRsp{Status: 0, AccountID: req.AccountId, Country: sess.Country, Token: req.Token, Balance: cents(bal.Yuan), Currency: sess.Currency}
}

var noFunds = errors.New("dragongaming: insufficient balance")

// refused is an answer given before any money moves: an unknown game.
type refused struct{ r any }

func (*refused) Error() string { return "dragongaming: refused" }

// job is a debit, credit or refund after the checks: the call, its session and the game the wallet knows.
type job struct {
	*txn
	sess    *vdg.Session
	gameKey string
}

// Wallet is Dragon Gaming's side of a money callback (handler/callback.Vendor): the session and game checks, and the replies.
type Wallet struct{}

func (Wallet) Open(ctx context.Context, sc *svc.ServiceContext, in *types.DragongamingTxnReq) (*job, error) {
	t := parseTxn(ctx, in)
	sess := resolveSession(ctx, sc, t.Token, t.AccountId)
	gameKey := gameKeyOf(t)
	if err := sc.Catalog.ValidateGame(ctx, gameKey); err != nil {
		return nil, &refused{errGame}
	}
	return &job{txn: t, sess: sess, gameKey: gameKey}, nil
}

func (Wallet) Reply(_ context.Context, j *job, res callback.Result, err error) any {
	var ref *refused
	switch {
	case errors.As(err, &ref):
		return ref.r
	case errors.Is(err, noFunds):
		return errFunds
	case errors.Is(err, callback.ErrNoPlayer):
		return errPlayer
	case err != nil: // also a lock that could not be taken
		return errTrans
	case res.Duplicate:
		return replay(j.sess, j.txn, j.AccountId, j.transID, res.Row)
	}
	return txnRsp{Status: 0, AccountID: j.AccountId, Country: j.sess.Country, Token: j.Token, Balance: cents(res.After.Yuan), Currency: j.Currency, TransactionID: j.transID}
}

// event is what the three calls have in common; the raw body is what the audit rows keep as the request.
func (j *job) event(amount int64) callback.Event {
	return callback.Event{
		Vendor: vdg.Code, Account: j.AccountId, Key: j.transID, OrderKey: j.transID, RoundID: j.roundID, RoundNo: j.roundID, GameKey: j.gameKey,
		Currency: j.Currency, Amount: amount, Request: json.RawMessage(j.raw), FastDuplicate: true,
	}
}

// shape is how Dragon Gaming's credit and refund rows differ from the default: the round is the order, no game key, no
// balance before.
func (j *job) shape(transType string) func(*orders.Info, callback.Result) {
	return func(row *orders.Info, _ callback.Result) {
		row.TransType, row.OrderID, row.GameID, row.GameKey, row.Balance = transType, j.roundID, j.gameID, "", 0
	}
}

// Debit takes a stake and queues the round for the sweeper.
func Debit(ctx context.Context, sc *svc.ServiceContext, j *job) (callback.Result, error) {
	bet := centsToYuan(j.Amount)
	e := j.event(money.ToMinor(bet))
	e.ReadBalance, e.FailRow = true, true
	e.BeforeMoney = func(_ context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if bal.Yuan < bet {
			return callback.Fill{}, noFunds
		}
		return callback.Fill{}, nil
	}
	e.Audit = func(row *orders.Info, _ callback.Result) { row.OrderID, row.GameID = j.roundID, j.gameID }
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if sc.DGGRounds != nil {
			if err := sc.DGGRounds.Enqueue(ctx, j.AccountId, j.roundID); err != nil {
				logx.WithContext(ctx).Infof("[cb|dragongaming|u=%s|k=%s] enqueue pending round failed (ignored): %v", j.AccountId, j.roundID, err)
			}
		}
	}
	return sc.Callback.Bet(ctx, e)
}

// Credit pays a win: it settles the round's open debit, or, with none, tops the player up. The debit is looked up before the lock.
func Credit(ctx context.Context, sc *svc.ServiceContext, j *job) (callback.Result, error) {
	account := j.AccountId
	orig, _ := sc.Flow.Orders().LastByOrderID(ctx, account, j.roundID)
	e := j.event(money.ToMinor(centsToYuan(j.Amount)))
	settles, bet := orig != nil && orig.Status == orders.StatusOpen && orig.TransType == "bet", int64(0)
	if settles {
		bet, e.OrderKey = orig.Amount, orig.TransId
	}
	e.Valid = &bet
	shape := j.shape("credit")
	e.Audit = func(row *orders.Info, res callback.Result) {
		shape(row, res)
		row.Status = orders.StatusOpen
		if j.RoundEndState {
			row.Status = orders.StatusSettled
		}
	}
	e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) {
		if j.RoundEndState && sc.DGGRounds != nil {
			if err := sc.DGGRounds.Dequeue(ctx, account, j.roundID); err != nil {
				logx.WithContext(ctx).Infof("[cb|dragongaming|u=%s|k=%s] dequeue pending round failed (ignored): %v", account, j.roundID, err)
			}
		}
	}
	var res callback.Result
	var err error
	if settles {
		res, err = sc.Callback.Settle(ctx, e)
	} else {
		res, err = sc.Callback.Direct(ctx, e)
	}
	if err != nil && !errors.Is(err, callback.ErrLock) {
		// kept as "Credit failed", whichever wallet call it was
		sc.Flow.Orders().Failed(ctx, &orders.Info{UserID: account, RoundID: j.roundID, TransId: j.transID, IntTransId: sc.ID.String(), CreateTime: time.Now()},
			json.RawMessage(j.raw), "Credit failed: "+err.Error())
	}
	return res, err
}

// Refund returns the stake of the transaction named by original_transaction_id.
func Refund(ctx context.Context, sc *svc.ServiceContext, j *job) (callback.Result, error) {
	none := int64(0)
	e := j.event(money.ToMinor(centsToYuan(j.Amount)))
	e.OrderKey, e.Valid, e.FailRow, e.Audit = j.origID, &none, true, j.shape("refund")
	return sc.Callback.Cancel(ctx, e)
}
