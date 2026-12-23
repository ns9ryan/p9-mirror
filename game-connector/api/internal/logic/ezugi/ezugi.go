// Package ezugi holds the logic behind Ezugi's wallet callbacks: auth, debit, credit, rollback, getToken and health. Every answer
// is HTTP 200 JSON with errorCode / errorDescription, and every call but health carries the hash of its body in a header.
//
// A debit opens an order under its transactionId. A credit settles it (debitTransactionId), or cancels it when returnReason is 1
// or 2, and is recorded as "credit_<transactionId>" plus a "debit_processed_<debitTransactionId>" marker that stops a second credit
// for the same debit. A rollback cancels a debit; one that arrives before its debit leaves a marker, so the debit that follows is
// refused.
//
// ponytail: the legacy pending-bet queue (the sweeper that settled forgotten bets) is not ported; the gateway has no sweepers.
package ezugi

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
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
	vez "oa.98ent.com/p9/game-connector/pkg/vendors/ezugi"

	"github.com/zeromicro/go-zero/core/logx"
)

// Ezugi error codes.
const (
	errCodeSuccess              = 0
	errCodeGeneral              = 1
	errCodeInsufficientFunds    = 3
	errCodeTokenNotFound        = 6
	errCodeUserNotFound         = 7
	errCodeTransactionNotFound  = 9
	errCodeInsufficientTipFunds = 11
	errCodeCurrencyMismatch     = 24
)

const betTypeTip = 3

var errorDescriptions = map[int]string{
	0:  "Completed successfully",
	1:  "General error",
	3:  "Insufficient funds",
	4:  "Operator limit to the player 1",
	5:  "Operator limit to the player 2",
	6:  "Token not found",
	7:  "User not found",
	8:  "User blocked",
	9:  "Transaction not found",
	10: "Transaction timed out",
	11: "Real balance is not enough for tipping",
	24: "Request currency does not match session currency",
}

const (
	txnAlreadyProcessedDesc      = "transaction already processed"
	debitTxnNotFoundDesc         = "debit transaction id not found"
	debitTxnAlreadyProcessedDesc = "debit transaction already processed"
	negativeAmountDesc           = "negative amount"
	mandatoryParamMissingDesc    = "mandatory parameter missing"
	unknownGameIDDesc            = "unknown game id"
	invalidBetTypeDesc           = "invalid bet type"
	currencyMismatchDesc         = "currency mismatch"
	invalidHashDesc              = "invalid hash"
	debitAfterRollbackDesc       = "debit after rollback"
	invalidAmountDesc            = "invalid amount"
	okDesc                       = "ok"
)

// debitMandatoryFields are the JSON keys a debit must carry, checked against the raw body (a typed struct would zero-fill a missing
// one). seatId is not among them: it is Blackjack only.
var debitMandatoryFields = []string{
	"gameId", "debitAmount", "platformId", "serverId", "transactionId", "token",
	"uid", "betTypeID", "tableId", "currency", "operatorId", "roundId",
	"timestamp",
}

// knownGameIDs are the Ezugi gameId values of spec 6.1.3, plus the ones the certification run uses (59 marble race, 71 auto claw
// roulette, 72 big cock knockout) and 49 Bonus Wheel.
var knownGameIDs = map[int64]bool{
	49: true, 59: true, 71: true, 72: true,
	1: true, 2: true, 3: true, 7: true, 10: true, 11: true, 12: true, 13: true,
	14: true, 15: true, 16: true, 17: true, 19: true, 20: true, 21: true,
	24: true, 25: true, 26: true, 27: true, 29: true, 30: true, 31: true,
	32: true, 38: true, 39: true, 43: true, 45: true, 46: true, 47: true,
	48: true, 50: true, 52: true, 53: true, 54: true, 55: true, 57: true,
	60: true, 61: true, 62: true, 63: true, 64: true, 65: true, 70: true,
	10001: true, 10002: true, 10003: true, 10004: true, 10005: true,
}

// validDebitBetTypes are the debit betTypeIDs of spec 6.1.4: 1 main bet, 3 tip, 4 insurance, 5 double, 6 split, 8 swap, 9 buy
// player card, 10 royal poker insurance, 11 buy dealer card, 24 call.
var validDebitBetTypes = map[int]bool{
	1: true, 3: true, 4: true, 5: true, 6: true,
	8: true, 9: true, 10: true, 11: true, 24: true,
}

// ---- request and answer shapes --------------------------------------------------------------------

type authReq struct {
	PlatformID int    `json:"platformId"`
	OperatorID int    `json:"operatorId"`
	Token      string `json:"token"`
	Timestamp  int64  `json:"timestamp"`
}

type authResp struct {
	OperatorID          int64   `json:"operatorId"`
	UID                 string  `json:"uid"`
	NickName            string  `json:"nickName"`
	Token               string  `json:"token"`
	PlayerTokenAtLaunch string  `json:"playerTokenAtLaunch"`
	Balance             float64 `json:"balance"`
	Currency            string  `json:"currency"`
	VIP                 string  `json:"VIP"`
	ErrorCode           int     `json:"errorCode"`
	ErrorDescription    string  `json:"errorDescription"`
	Timestamp           int64   `json:"timestamp"`
}

type debitReq struct {
	GameID        int64   `json:"gameId"`
	DebitAmount   float64 `json:"debitAmount"`
	PlatformID    int64   `json:"platformId"`
	ServerID      int64   `json:"serverId"`
	TransactionID string  `json:"transactionId"`
	Token         string  `json:"token"`
	UID           string  `json:"uid"`
	BetTypeID     int     `json:"betTypeID"`
	TableID       int64   `json:"tableId"`
	SeatID        string  `json:"seatId"`
	Currency      string  `json:"currency"`
	OperatorID    int     `json:"operatorId"`
	RoundID       int64   `json:"roundId"`
	Timestamp     int64   `json:"timestamp"`
}

type debitResp struct {
	UID              string  `json:"uid"`
	OperatorID       int     `json:"operatorId"`
	NickName         string  `json:"nickName"`
	Token            string  `json:"token"`
	Balance          float64 `json:"balance"`
	TransactionID    string  `json:"transactionId"`
	Timestamp        int64   `json:"timestamp"`
	Currency         string  `json:"currency"`
	ErrorCode        int     `json:"errorCode"`
	RoundID          int64   `json:"roundId"`
	BonusAmount      float64 `json:"bonusAmount"`
	ErrorDescription string  `json:"errorDescription"`
}

type creditReq struct {
	GameID             int64   `json:"gameId"`
	DebitTransactionID string  `json:"debitTransactionId"`
	IsEndRound         bool    `json:"isEndRound"`
	CreditIndex        string  `json:"creditIndex"`
	GameDataString     string  `json:"gameDataString"`
	PlatformID         int64   `json:"platformId"`
	ServerID           int64   `json:"serverId"`
	TransactionID      string  `json:"transactionId"`
	Token              string  `json:"token"`
	UID                string  `json:"uid"`
	ReturnReason       int64   `json:"returnReason"`
	BetTypeID          int64   `json:"betTypeID"`
	TableID            int64   `json:"tableId"`
	SeatID             string  `json:"seatId"`
	Currency           string  `json:"currency"`
	CreditAmount       float64 `json:"creditAmount"`
	OperatorID         int     `json:"operatorId"`
	RoundID            int64   `json:"roundId"`
	Timestamp          int64   `json:"timestamp"`
}

type creditResp struct {
	OperatorID       int     `json:"operatorId"`
	UID              string  `json:"uid"`
	NickName         string  `json:"nickName"`
	Token            string  `json:"token"`
	Balance          float64 `json:"balance"`
	TransactionID    string  `json:"transactionId"`
	Currency         string  `json:"currency"`
	Timestamp        int64   `json:"timestamp"`
	ErrorCode        int     `json:"errorCode"`
	RoundID          int64   `json:"roundId"`
	BonusAmount      float64 `json:"bonusAmount"`
	ErrorDescription string  `json:"errorDescription"`
}

type rollbackReq struct {
	OperatorID     int     `json:"operatorId"`
	UID            string  `json:"uid"`
	TransactionID  string  `json:"transactionId"`
	GameID         int64   `json:"gameId"`
	Token          string  `json:"token"`
	RollbackAmount float64 `json:"rollbackAmount"`
	BetTypeID      int64   `json:"betTypeID"`
	ServerID       int64   `json:"serverId"`
	RoundID        int64   `json:"roundId"`
	Currency       string  `json:"currency"`
	SeatID         string  `json:"seatId"`
	PlatformID     int64   `json:"platformId"`
	TableID        int64   `json:"tableId"`
	Timestamp      int64   `json:"timestamp"`
}

type rollbackResp struct {
	ErrorCode        int     `json:"errorCode"`
	ErrorDescription string  `json:"errorDescription"`
	Timestamp        int64   `json:"timestamp"`
	OperatorID       int     `json:"operatorId"`
	RoundID          int64   `json:"roundId"`
	UID              string  `json:"uid"`
	Token            string  `json:"token"`
	Balance          float64 `json:"balance"`
	TransactionID    string  `json:"transactionId"`
	Currency         string  `json:"currency"`
}

type errorResponse struct {
	OperatorId          int      `json:"operatorId,omitempty"` // mandatory once authenticated; omitted while unauthenticated
	Uid                 string   `json:"uid,omitempty"`
	NickName            string   `json:"nickName,omitempty"`
	Token               string   `json:"token,omitempty"`
	PlayerTokenAtLaunch string   `json:"playerTokenAtLaunch,omitempty"`
	Balance             *float64 `json:"balance,omitempty"` // a pointer, so a genuine 0 balance still serializes
	Currency            string   `json:"currency,omitempty"`
	TransactionId       string   `json:"transactionId,omitempty"` // financial calls only
	RoundId             int64    `json:"roundId,omitempty"`       // financial calls only
	BonusAmount         float64  `json:"bonusAmount,omitempty"`
	VIP                 string   `json:"VIP,omitempty"`
	ClientIP            string   `json:"clientIP,omitempty"`
	ErrorCode           int      `json:"errorCode"`
	ErrorDescription    string   `json:"errorDescription"`
	Timestamp           int64    `json:"timestamp"` // UNIX ms
}

type getTokenReq struct {
	CurrentToken string `json:"currentToken"`
	GameID       int    `json:"gameId"`
	UID          string `json:"uid"`
	TableID      int64  `json:"tableId"`
	OperatorID   int    `json:"operatorId"`
	Timestamp    int64  `json:"timestamp"`
}

type getTokenResp struct {
	ErrorCode        int     `json:"errorCode"`
	ErrorDescription string  `json:"errorDescription"`
	OperatorID       int     `json:"operatorId"`
	Token            string  `json:"token"`
	Balance          float64 `json:"balance"`
	Currency         string  `json:"currency,omitempty"`
	UID              string  `json:"uid"`
	Timestamp        int64   `json:"timestamp"`
}

func floorBalance(balance float64) float64 { return money.FloorBal(balance, 2) }

// newError builds an error answer. It reports the balance only when the answer names a player (uid or token set): operatorId alone
// must not carry it, and a genuine 0 balance must still show on an authenticated error.
func newError(code int, operatorID int, uid, token, currency string, balance float64, txn string, roundID int64) errorResponse {
	r := errorResponse{
		OperatorId: operatorID, Uid: uid, Token: token, Currency: currency, TransactionId: txn, RoundId: roundID,
		ErrorCode: code, ErrorDescription: errorDescriptions[code], Timestamp: time.Now().UnixMilli(),
	}
	if uid != "" || token != "" {
		b := floorBalance(balance)
		r.Balance = &b
	}
	return r
}

// newErrorDesc is newError with the vendor-spec wording, where the code alone does not tell the situation (code 9 covers several).
func newErrorDesc(code int, desc string, operatorID int, uid, token, currency string, balance float64, txn string, roundID int64) errorResponse {
	r := newError(code, operatorID, uid, token, currency, balance, txn, roundID)
	r.ErrorDescription = desc
	return r
}

func newRollbackResp(code int, desc string, operatorID int, uid, token, currency string, balance float64, txn string, roundID int64) rollbackResp {
	if desc == "" {
		desc = errorDescriptions[code]
	}
	return rollbackResp{
		ErrorCode: code, ErrorDescription: desc, Timestamp: time.Now().UnixMilli(), OperatorID: operatorID, RoundID: roundID,
		UID: uid, Token: token, Balance: floorBalance(balance), TransactionID: txn, Currency: currency,
	}
}

func newDebitResp(uid string, operatorID int, nickName, token string, balance float64, txn, currency string, roundID int64, desc string) debitResp {
	if desc == "" {
		desc = errorDescriptions[errCodeSuccess]
	}
	return debitResp{
		UID: uid, OperatorID: operatorID, NickName: nickName, Token: token, Balance: floorBalance(balance), TransactionID: txn,
		Timestamp: time.Now().UnixMilli(), Currency: currency, ErrorCode: errCodeSuccess, RoundID: roundID, ErrorDescription: desc,
	}
}

func newCreditResp(code int, desc string, operatorID int, uid, nickName, token, currency string, balance float64, txn string, roundID int64) creditResp {
	if desc == "" {
		desc = errorDescriptions[code]
	}
	return creditResp{
		UID: uid, OperatorID: operatorID, NickName: nickName, Token: token, Balance: floorBalance(balance), TransactionID: txn,
		Currency: currency, Timestamp: time.Now().UnixMilli(), ErrorCode: code, RoundID: roundID, ErrorDescription: desc,
	}
}

// BadBody is what a body that is not JSON gets.
var BadBody any = newError(errCodeGeneral, 0, "", "", "", 0, "", 0)

func plain(code int) errorResponse { return newError(code, 0, "", "", "", 0, "", 0) }

// ---- shared steps ---------------------------------------------------------------------------------

type call struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	st  *vez.State
	cfg vez.Config
}

// start checks the hash header against the raw body and decodes it into dst. A non-nil answer ends the call.
func start(ctx context.Context, sc *svc.ServiceContext, dst any) (*call, any) {
	cfg, err := vendorcfg.Load[vez.Config](ctx, sc.VendorCfg, vez.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|ezugi] config unavailable, request refused: %v", err)
		return nil, newErrorDesc(errCodeGeneral, invalidHashDesc, 0, "", "", "", 0, "", 0)
	}
	body := vendorhttp.Body(ctx)
	if !vez.HashOK(vendorhttp.Header(ctx, "hash"), body, cfg.SecretKey) {
		return nil, newErrorDesc(errCodeGeneral, invalidHashDesc, 0, "", "", "", 0, "", 0)
	}
	c := &call{ctx: ctx, sc: sc, f: sc.Flow, st: sc.EzugiState, cfg: cfg}
	if dst != nil {
		if err := json.Unmarshal(body, dst); err != nil {
			return nil, plain(errCodeGeneral)
		}
	}
	return c, nil
}

// session checks the session token of a financial call (refreshing it) and that it belongs to uid. It returns the session and the
// numeric user id, or the answer that ends the call. echo is the answer for failures that can name the request.
func (c *call) session(token, uid string, operatorID int, currency, txn string, roundID int64) (*vez.UserInfo, int64, any) {
	ok, err := c.st.TouchSession(c.ctx, token)
	if err != nil || !ok {
		// token unverified: nothing is echoed
		return nil, 0, plain(errCodeTokenNotFound)
	}
	session, err := c.st.Session(c.ctx, token)
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[cb|ezugi] GetSessionInfo failed: %v", err)
		return nil, 0, newError(errCodeGeneral, operatorID, uid, token, currency, 0, txn, roundID)
	}
	if session == nil {
		// the key expired between the touch and the read
		return nil, 0, plain(errCodeTokenNotFound)
	}
	if session.ID != uid {
		// the token is valid but belongs to another player
		return nil, 0, plain(errCodeUserNotFound)
	}
	id, err := strconv.ParseInt(uid, 10, 64)
	if err != nil {
		return nil, 0, newError(errCodeUserNotFound, operatorID, uid, token, currency, 0, txn, roundID)
	}
	return session, id, nil
}

// refusal is an answer a step gives instead of moving money.
type refusal struct{ r any }

func (refusal) Error() string { return "refused" }

// answer is the reply of a call the Processor ended: a refusal carries its own, anything else (a lock that failed) answers
// with fallback.
func answer(err error, fallback any) any {
	var rf refusal
	if errors.As(err, &rf) {
		return rf.r
	}
	return fallback
}

// shape gives an audit row Ezugi's form: the game in game_id only, no update time.
func shape(r *orders.Info, gameID, currency string, balance int64) {
	r.Currency, r.Balance, r.GameID, r.GameKey, r.UpdateTime = currency, balance, gameID, "", time.Time{}
}

func (c *call) balance(ctx context.Context, account string) (*walletflow.Balance, error) {
	return c.f.BalanceOf(ctx, vez.Code, account, "")
}

// failed records a failed wallet call in the audit table only.
func (c *call) failed(account, roundID, transID string, req any, reason string) {
	c.f.Orders().Failed(c.ctx, &orders.Info{UserID: account, RoundID: roundID, TransId: transID, IntTransId: c.sc.ID.String(), CreateTime: time.Now()}, req, reason)
}

func missingFields(body []byte, required []string) []string {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return required
	}
	var missing []string
	for _, key := range required {
		if _, ok := raw[key]; !ok {
			missing = append(missing, key)
		}
	}
	return missing
}

// debitProcessedKey marks that a debit has been settled or cancelled by a credit, whatever that credit's own transactionId was.
func debitProcessedKey(debitTransactionID string) string {
	return "debit_processed_" + debitTransactionID
}

func walletLogID(id int64) string { return strconv.FormatInt(id, 10) }

// ---- Auth -----------------------------------------------------------------------------------------

// Auth trades the launch token for a session token and answers the player and balance.
func Auth(ctx context.Context, sc *svc.ServiceContext, _ *types.EzugiReq) any {
	var req authReq
	c, deny := start(ctx, sc, &req)
	if deny != nil {
		return deny
	}
	user, ok, err := c.st.Initial(ctx, req.Token)
	if err != nil || !ok {
		return newError(errCodeTokenNotFound, req.OperatorID, "", "", "", 0, "", 0)
	}
	if user.Token != req.Token {
		return plain(errCodeTokenNotFound)
	}
	if err := c.st.RemoveInitial(ctx, user.Token); err != nil {
		logx.WithContext(ctx).Errorf("[cb|ezugi] remove launch token failed: %v", err)
	}
	sessionToken, err := vez.NewToken()
	if err != nil {
		return plain(errCodeGeneral)
	}
	user.SessionToken = sessionToken
	if err := c.st.SaveSession(ctx, user); err != nil {
		logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s] save session token failed: %v", user.Name, err)
	}
	bal, err := c.balance(ctx, user.Name)
	if err != nil {
		// ponytail: the legacy handler dereferenced the nil balance here (a panic); this answers user not found instead.
		logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s] Auth balance failed: %v", user.Name, err)
		return newError(errCodeUserNotFound, req.OperatorID, "", "", "", 0, "", 0)
	}
	return authResp{
		OperatorID: int64(c.cfg.IntegratorCode), UID: user.ID, NickName: user.Name, Token: sessionToken, PlayerTokenAtLaunch: user.Token,
		Balance: floorBalance(bal.Yuan), Currency: bal.Currency, VIP: "0", ErrorCode: 0, ErrorDescription: "Completed successfully",
		Timestamp: time.Now().UnixMilli(),
	}
}

// Debit, Credit and Rollback run on callback.Processor. What is Ezugi's own stays in the vendor: the checks and the balance read before
// the lock (BeforeLock), the pending-rollback marker, the per-debit "processed" marker row (a Tx.Row after the credit's own), and a
// settle the wallet says is already done, answered as a repeat (FailRowUnless).
// ---- Debit ----------------------------------------------------------------------------------------

func Debit(ctx context.Context, sc *svc.ServiceContext, _ *types.EzugiReq) any {
	var req debitReq
	c, deny := start(ctx, sc, nil)
	if deny != nil {
		return deny
	}
	if missing := missingFields(vendorhttp.Body(ctx), debitMandatoryFields); len(missing) > 0 {
		return newErrorDesc(errCodeGeneral, mandatoryParamMissingDesc, 0, "", "", "", 0, "", 0)
	}
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		return plain(errCodeGeneral)
	}
	session, uid, deny := c.session(req.Token, req.UID, req.OperatorID, req.Currency, req.TransactionID, req.RoundID)
	if deny != nil {
		return deny
	}
	account := c.st.LoginName(ctx, uid)
	gameID := strconv.FormatInt(req.GameID, 10)
	roundID := strconv.FormatInt(req.RoundID, 10)

	var bal *walletflow.Balance // read before the lock, by BeforeLock
	e := callback.Event{Vendor: vez.Code, Account: account, Key: req.TransactionID, OrderKey: req.TransactionID, RoundID: roundID, RoundNo: roundID,
		GameKey: gameID, Amount: money.ToMinor(req.DebitAmount), Request: req, FastDuplicate: true, FailRow: true}
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		if pending, _ := c.st.PendingRollback(ctx, account, req.TransactionID); pending != nil {
			bal, cur := 0.0, req.Currency
			if b, err := c.balance(ctx, account); err == nil {
				bal, cur = b.Yuan, b.Currency
			}
			_ = c.st.ClearPendingRollback(ctx, account, req.TransactionID)
			return refusal{newErrorDesc(errCodeGeneral, debitAfterRollbackDesc, req.OperatorID, req.UID, req.Token, cur, bal, req.TransactionID, req.RoundID)}
		}
		b, err := c.balance(ctx, account)
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s] Debit balance failed: %v", account, err)
			return refusal{newError(errCodeUserNotFound, req.OperatorID, req.UID, req.Token, req.Currency, 0, req.TransactionID, req.RoundID)}
		}
		bal = b
		deny := func(desc string) error {
			return refusal{newErrorDesc(errCodeGeneral, desc, req.OperatorID, req.UID, req.Token, b.Currency, b.Yuan, req.TransactionID, req.RoundID)}
		}
		switch {
		case !knownGameIDs[req.GameID]:
			return deny(unknownGameIDDesc)
		case !validDebitBetTypes[req.BetTypeID]:
			return deny(invalidBetTypeDesc)
		case req.Currency != b.Currency:
			return refusal{newErrorDesc(errCodeCurrencyMismatch, currencyMismatchDesc, 0, "", "", "", 0, "", 0)}
		case req.DebitAmount < 0:
			return deny(negativeAmountDesc)
		case b.Yuan < req.DebitAmount:
			code := errCodeInsufficientFunds
			if req.BetTypeID == betTypeTip {
				code = errCodeInsufficientTipFunds
			}
			return refusal{newError(code, req.OperatorID, req.UID, req.Token, b.Currency, b.Yuan, req.TransactionID, req.RoundID)}
		}
		return nil
	}
	e.Audit = func(r *orders.Info, _ callback.Result) { shape(r, gameID, bal.Currency, bal.Minor) }
	e.Response = func(res callback.Result) any {
		return newDebitResp(req.UID, req.OperatorID, session.Name, req.Token, res.After.Yuan, req.TransactionID, bal.Currency, req.RoundID, "")
	}
	res, err := sc.Callback.Bet(ctx, e)
	switch {
	case errors.Is(err, callback.ErrInsufficient) || (err != nil && !errors.Is(err, callback.ErrLock) && !isRefusal(err)):
		curBal, curCcy := bal.Yuan, bal.Currency
		if latest, berr := c.balance(ctx, account); berr == nil {
			curBal, curCcy = latest.Yuan, latest.Currency
		}
		code := errCodeGeneral
		if errors.Is(err, callback.ErrInsufficient) {
			code = errCodeInsufficientFunds
			if req.BetTypeID == betTypeTip {
				code = errCodeInsufficientTipFunds
			}
		}
		return newError(code, req.OperatorID, req.UID, req.Token, curCcy, curBal, req.TransactionID, req.RoundID)
	case err != nil:
		var lockFailed any
		if bal != nil {
			lockFailed = newError(errCodeGeneral, req.OperatorID, req.UID, req.Token, bal.Currency, bal.Yuan, req.TransactionID, req.RoundID)
		}
		return answer(err, lockFailed)
	case res.Duplicate:
		return newDebitResp(req.UID, req.OperatorID, session.Name, req.Token, money.ToYuan(res.Row.BalanceNew), req.TransactionID, req.Currency, req.RoundID, txnAlreadyProcessedDesc)
	}
	return res.Body
}

func isRefusal(err error) bool {
	var rf refusal
	return errors.As(err, &rf)
}

// ---- Credit ---------------------------------------------------------------------------------------

func Credit(ctx context.Context, sc *svc.ServiceContext, _ *types.EzugiReq) any {
	var req creditReq
	c, deny := start(ctx, sc, &req)
	if deny != nil {
		return deny
	}
	session, uid, deny := c.session(req.Token, req.UID, req.OperatorID, req.Currency, req.TransactionID, req.RoundID)
	if deny != nil {
		return deny
	}
	account := c.st.LoginName(ctx, uid)
	gameID := strconv.FormatInt(req.GameID, 10)
	roundID := strconv.FormatInt(req.RoundID, 10)
	creditKey := "credit_" + req.TransactionID

	var bal *walletflow.Balance // read before the lock, by BeforeLock
	var orig *orders.Info       // the debit this credit answers
	e := callback.Event{Vendor: vez.Code, Account: account, Key: creditKey, RoundID: roundID, Request: req, FastDuplicate: true}
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		b, err := c.balance(ctx, account)
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s] Credit balance failed uid=%d: %v", account, uid, err)
			return refusal{newError(errCodeUserNotFound, req.OperatorID, req.UID, req.Token, req.Currency, 0, req.TransactionID, req.RoundID)}
		}
		bal = b
		notFound := refusal{newErrorDesc(errCodeTransactionNotFound, debitTxnNotFoundDesc, req.OperatorID, req.UID, req.Token, b.Currency, b.Yuan, req.TransactionID, req.RoundID)}
		if req.DebitTransactionID == "" {
			return notFound
		}
		if orig, _ = c.f.Orders().ByTransID(ctx, account, req.DebitTransactionID); orig == nil {
			return notFound
		}
		if done, _ := c.f.Orders().ByTransID(ctx, account, debitProcessedKey(req.DebitTransactionID)); done != nil {
			return refusal{newErrorDesc(errCodeGeneral, debitTxnAlreadyProcessedDesc, req.OperatorID, req.UID, req.Token, b.Currency, b.Yuan, req.TransactionID, req.RoundID)}
		}
		return nil
	}
	res, err := sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		ce := callback.Event{Vendor: vez.Code, Account: account, Key: creditKey, OrderKey: req.DebitTransactionID, RoundID: roundID, GameKey: gameID, Request: req, FailRow: true}
		ce.Audit = func(r *orders.Info, _ callback.Result) { shape(r, gameID, "", 0); r.OrderID = req.TransactionID }
		failed := refusal{newError(errCodeTransactionNotFound, req.OperatorID, req.UID, req.Token, bal.Currency, bal.Yuan, req.TransactionID, req.RoundID)}

		// the credit's record is followed by a marker that stops a second credit for the same debit
		marker := func(r callback.Result, transType string, status int) {
			me := callback.Event{Vendor: vez.Code, Account: account, Key: debitProcessedKey(req.DebitTransactionID), OrderKey: req.TransactionID, RoundID: roundID, GameKey: gameID, Request: req}
			me.Audit = func(row *orders.Info, _ callback.Result) {
				shape(row, gameID, "", 0)
				row.TransType, row.Status, row.BalanceNew, row.WalletLogId = transType, status, r.After.Minor, ""
			}
			me.Response = func(callback.Result) any { return r.Body }
			tx.Row(ctx, me)
		}

		if req.ReturnReason == 1 || req.ReturnReason == 2 {
			ce.Amount = orig.Amount
			ce.Response = func(r callback.Result) any {
				return newCreditResp(errCodeSuccess, okDesc, req.OperatorID, req.UID, session.Name, req.Token, bal.Currency, r.After.Yuan, req.TransactionID, req.RoundID)
			}
			r, err := tx.Cancel(ctx, ce)
			if err != nil {
				return callback.Result{}, failed
			}
			marker(r, "cancel", orders.StatusCancelled)
			return r, nil
		}

		valid := orig.Amount
		ce.Amount, ce.Valid = money.ToMinor(req.CreditAmount), &valid
		ce.FailRowUnless = func(err error) bool { return errors.Is(err, wallet.ErrInvalidOrderStatus) }
		ce.Response = func(r callback.Result) any {
			return newCreditResp(errCodeSuccess, "", req.OperatorID, req.UID, session.Name, req.Token, bal.Currency, r.After.Yuan, req.TransactionID, req.RoundID)
		}
		r, err := tx.Settle(ctx, ce)
		if err != nil {
			if errors.Is(err, wallet.ErrInvalidOrderStatus) { // the wallet has settled it already: answered as a repeat
				var cur float64
				if cached, _ := c.f.Orders().ByTransID(ctx, account, creditKey); cached != nil && cached.BalanceNew > 0 {
					cur = money.ToYuan(cached.BalanceNew)
				} else {
					b, berr := c.balance(ctx, account)
					if berr != nil {
						logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s|k=%s] Credit idempotent balance fallback failed: %v", account, req.TransactionID, berr)
						return callback.Result{}, failed
					}
					cur = b.Yuan
				}
				return callback.Result{Body: newCreditResp(errCodeSuccess, txnAlreadyProcessedDesc, req.OperatorID, req.UID, session.Name, req.Token, bal.Currency, cur, req.TransactionID, req.RoundID)}, nil
			}
			return callback.Result{}, failed
		}
		marker(r, "settle", orders.StatusSettled)
		return r, nil
	})
	switch {
	case err != nil:
		var lockFailed any
		if bal != nil {
			lockFailed = newError(errCodeGeneral, req.OperatorID, req.UID, req.Token, bal.Currency, bal.Yuan, req.TransactionID, req.RoundID)
		}
		return answer(err, lockFailed)
	case res.Duplicate:
		return newCreditResp(errCodeSuccess, txnAlreadyProcessedDesc, req.OperatorID, req.UID, session.Name, req.Token, req.Currency, money.ToYuan(res.Row.BalanceNew), req.TransactionID, req.RoundID)
	}
	return res.Body
}

// ---- Rollback -------------------------------------------------------------------------------------

func Rollback(ctx context.Context, sc *svc.ServiceContext, _ *types.EzugiReq) any {
	var req rollbackReq
	c, deny := start(ctx, sc, &req)
	if deny != nil {
		return deny
	}
	_, uid, deny := c.session(req.Token, req.UID, req.OperatorID, req.Currency, req.TransactionID, req.RoundID)
	if deny != nil {
		return deny
	}
	account := c.st.LoginName(ctx, uid)
	roundID := strconv.FormatInt(req.RoundID, 10)
	gameID := strconv.FormatInt(req.GameID, 10)

	var bal *walletflow.Balance // read before the lock, by BeforeLock
	processed := func() any {
		return newRollbackResp(errCodeSuccess, txnAlreadyProcessedDesc, req.OperatorID, req.UID, req.Token, bal.Currency, bal.Yuan, req.TransactionID, req.RoundID)
	}
	// The rollback is recorded under the debit's own transaction id, so the duplicate check is its own: the debit is gone or
	// already cancelled.
	e := callback.Event{Vendor: vez.Code, Account: account, Key: req.TransactionID, OrderKey: req.TransactionID, RoundID: roundID, GameKey: gameID,
		Amount: money.ToMinor(req.RollbackAmount), Request: req, FailRow: true}
	e.Duplicate = func(ctx context.Context) *orders.Info {
		if again, _ := c.f.Orders().ByTransID(ctx, account, req.TransactionID); again == nil || again.Status == orders.StatusCancelled {
			return &orders.Info{}
		}
		return nil
	}
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error {
		orig, _ := c.f.Orders().ByTransID(ctx, account, req.TransactionID)
		if orig == nil {
			if err := c.st.MarkPendingRollback(ctx, account, req.TransactionID, req.RollbackAmount); err != nil {
				logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s|k=%s] Rollback pending-mark failed: %v", account, req.TransactionID, err)
			}
			bal, cur := 0.0, req.Currency
			if b, _ := c.balance(ctx, account); b != nil {
				bal, cur = b.Yuan, b.Currency
			}
			return refusal{newError(errCodeTransactionNotFound, req.OperatorID, req.UID, req.Token, cur, bal, req.TransactionID, req.RoundID)}
		}
		b, err := c.balance(ctx, account)
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s] Rollback balance failed uid=%d: %v", account, uid, err)
			return refusal{newError(errCodeUserNotFound, req.OperatorID, req.UID, req.Token, req.Currency, 0, req.TransactionID, req.RoundID)}
		}
		bal = b
		switch {
		case orig.Status == orders.StatusCancelled:
			return refusal{processed()}
		case orig.Status != orders.StatusOpen:
			return refusal{newError(errCodeTransactionNotFound, req.OperatorID, req.UID, req.Token, b.Currency, b.Yuan, req.TransactionID, req.RoundID)}
		case req.RollbackAmount != money.ToYuan(orig.Amount):
			return refusal{newErrorDesc(errCodeGeneral, invalidAmountDesc, req.OperatorID, req.UID, req.Token, b.Currency, b.Yuan, req.TransactionID, req.RoundID)}
		}
		return nil
	}
	e.Audit = func(r *orders.Info, _ callback.Result) {
		shape(r, gameID, bal.Currency, bal.Minor)
		r.TransType = "rollback"
	}
	e.Response = func(res callback.Result) any {
		return newRollbackResp(errCodeSuccess, "", req.OperatorID, req.UID, req.Token, bal.Currency, res.After.Yuan, req.TransactionID, req.RoundID)
	}
	res, err := sc.Callback.Cancel(ctx, e)
	switch {
	case err != nil:
		var failed any
		if bal != nil {
			failed = newError(errCodeGeneral, req.OperatorID, req.UID, req.Token, bal.Currency, bal.Yuan, req.TransactionID, req.RoundID)
		}
		return answer(err, failed)
	case res.Duplicate:
		return processed()
	}
	return res.Body
}

// ---- Health and GetToken --------------------------------------------------------------------------

// Health answers that the gateway is up. It takes no hash.
func Health(context.Context, *svc.ServiceContext, *types.EzugiReq) any {
	return map[string]string{"status": "ok", "vendor": "ezugi"}
}

// GetToken issues a new session token for a player (spec 5.7.2). The old token is not touched: it stays valid until it expires.
func GetToken(ctx context.Context, sc *svc.ServiceContext, _ *types.EzugiReq) any {
	var req getTokenReq
	c, deny := start(ctx, sc, &req)
	if deny != nil {
		return deny
	}
	// an error answer echoes the token Ezugi sent, since there is no new one yet
	fail := func(code int) any {
		return newError(code, req.OperatorID, req.UID, req.CurrentToken, "", 0, "", 0)
	}
	if req.UID == "" {
		return fail(errCodeUserNotFound)
	}
	// the current token is only read: if it is unknown or expired that is allowed (Ezugi asks for a replacement, and the hash-checked
	// uid names the player), but one that belongs to another player is refused
	session, err := c.st.Session(ctx, req.CurrentToken)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|ezugi] GetToken session read failed: %v", err)
		return fail(errCodeGeneral)
	}
	if session == nil {
		return fail(errCodeTokenNotFound)
	}
	if session.ID != req.UID {
		return fail(errCodeUserNotFound)
	}
	uid, err := strconv.ParseInt(req.UID, 10, 64)
	if err != nil {
		return fail(errCodeUserNotFound)
	}
	account := c.st.LoginName(ctx, uid)
	bal, err := c.balance(ctx, account)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s] GetToken balance failed uid=%d: %v", account, uid, err)
		return fail(errCodeUserNotFound)
	}
	newToken, err := vez.NewToken()
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s] GetToken token failed: %v", account, err)
		return fail(errCodeGeneral)
	}
	if err := c.st.SaveSession(ctx, vez.UserInfo{ID: req.UID, SessionToken: newToken, Name: session.Name}); err != nil {
		logx.WithContext(ctx).Errorf("[cb|ezugi|u=%s] GetToken save session failed: %v", account, err)
		return fail(errCodeGeneral)
	}
	return getTokenResp{
		ErrorCode: errCodeSuccess, ErrorDescription: "ok", OperatorID: req.OperatorID, Token: newToken,
		Balance: floorBalance(bal.Yuan), Currency: bal.Currency, UID: req.UID, Timestamp: time.Now().UnixMilli(),
	}
}
