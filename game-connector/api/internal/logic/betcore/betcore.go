// Package betcore holds the logic behind BETCORE's partner callbacks (TVBET, BetOnGames and ElCasino are sub-brands).
//
// Every request body is an RS256 JWT whose "data" claim holds the payload. payments/make, rollbacks/make and cashback-payments/make
// are asynchronous: the JWT is verified, 200 is answered at once, the transaction is booked under the player's lock afterwards, and the
// result is reported with POST /payments/accept (/rollbacks/accept, /cashback-payments/accept) within BETCORE's 30 seconds.
//
// Transaction types: -1 bet (a wallet order); 1 payout (0 is a loss; settles); 2 bet refund (cancels); -2 payback (rolls the payout
// back, the order is unsettled again); 4 jackpot (added onto the booked payout: rollback, then settle with the cumulative total).
package betcore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vbc "oa.98ent.com/p9/game-connector/pkg/vendors/betcore"

	"github.com/zeromicro/go-zero/core/logx"
)

// acceptWindow is how long a transaction may take to book and be reported: BETCORE's 30 seconds, less a margin.
const acceptWindow = 28 * time.Second

// MaxBody caps inbound bodies: the JWT is verified only after the body is read, and a make-list batch is the largest legitimate payload.
const MaxBody = 4 << 20

// Request payloads (the decoded "data" claim). Numbers are json.Number because BETCORE sends amounts as strings but ids and types as
// numbers, and has been seen to vary.
type txData struct {
	Amount          json.Number `json:"Amount"`
	TaxAmount       json.Number `json:"TaxAmount"`
	BetId           json.Number `json:"BetId"`
	PartnerUserId   string      `json:"PartnerUserId"`
	TransactionType int         `json:"TransactionType"`
	PromoCode       string      `json:"PromoCode"`
	IssueId         string      `json:"IssueId"`
	BonusType       string      `json:"BonusType"`
}

type authData struct {
	RefreshToken string `json:"RefreshToken"`
}

type userData struct {
	PartnerUserId string `json:"PartnerUserId"`
}

type betData struct {
	BetId json.Number `json:"BetId"`
}

type cashbackData struct {
	CashbackId      json.Number `json:"CashbackId"`
	PartnerUserId   string      `json:"PartnerUserId"`
	TransactionType int         `json:"TransactionType"` // 1 payment, -1 cancellation
	Amount          json.Number `json:"Amount"`
	TaxAmount       json.Number `json:"TaxAmount"`
}

// Response values.
type authValue struct {
	RefreshToken  string `json:"RefreshToken"`
	PartnerUserId string `json:"PartnerUserId"`
	CurrencyCode  string `json:"CurrencyCode"`
	IsTest        bool   `json:"IsTest"`
}

type balanceValue struct {
	Balance string `json:"Balance"`
}

type infoValue struct {
	BetId           int64  `json:"BetId"`
	Created         int64  `json:"Created"`
	PartnerUserId   string `json:"PartnerUserId"`
	TransactionId   string `json:"TransactionId"`
	TransactionType int    `json:"TransactionType"`
	Amount          string `json:"Amount"`
}

// reply is the answer to a callback: HTTP 200 for ErrorCode 200, HTTP 400 otherwise.
func reply(code int, msg string, value any) any {
	status := 200
	if code != vbc.CodeOK {
		status = 400
	}
	return vendorhttp.Status{Code: status, Body: vbc.Resp{ErrorCode: code, Message: msg, Value: value}}
}

// background runs the asynchronous part of the callbacks; Drain waits for it (tests and shutdown).
var background sync.WaitGroup

// Drain waits for every transaction still being booked after its callback was answered.
func Drain() { background.Wait() }

// async runs fn after the HTTP answer, on a context that outlives the request (with BETCORE's accept window as its deadline), and logs
// any panic.
func async(ctx context.Context, fn func(ctx context.Context)) {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), acceptWindow)
	background.Add(1)
	go func() {
		defer background.Done()
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				logx.WithContext(cctx).Errorf("[cb|betcore] panic: %v", r)
			}
		}()
		fn(cctx)
	}()
}

type env struct {
	sc  *svc.ServiceContext
	cfg vbc.Config
}

func (e env) orders() walletflow.Orders { return e.sc.Flow.Orders() }

// parse verifies the JWT of a body and decodes its data claim into out. On failure it returns the answer to give.
func parse(ctx context.Context, sc *svc.ServiceContext, route string, body []byte, out any) (env, any) {
	cfg, err := sc.Betcore.Config(ctx)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|betcore] no config: %v", err)
		return env{}, reply(vbc.CodeJWTInvalid, "JWT token validation failed", nil)
	}
	data, err := sc.Betcore.VerifyJWT(ctx, cfg, body)
	if err != nil {
		logx.WithContext(ctx).Infof("[cb|betcore] JWT verify failed: %v", err)
		return env{}, reply(vbc.CodeJWTInvalid, "JWT token validation failed", nil)
	}
	logx.WithContext(ctx).Infof("[cb|betcore] %s data=%s", route, data)
	if err := json.Unmarshal(data, out); err != nil {
		logx.WithContext(ctx).Infof("[cb|betcore] bad data claim: %v", err)
		return env{}, reply(vbc.CodeBadRequest, "Invalid request parameters", nil)
	}
	return env{sc: sc, cfg: cfg}, nil
}

// BadBody is what a body that cannot be read gets.
func BadBody() any { return reply(vbc.CodeBadRequest, "Invalid request parameters", nil) }

func units(v float64) int64 { return money.ToMinor(v) }

// The bet's order key, also its PartnerTransactionId.
func betKey(betID int64) string { return fmt.Sprintf("-1-%d", betID) }

// trackFailure writes an audit-only record for a failed wallet call.
func (e env) trackFailure(ctx context.Context, player string, betID int64, transID string, req any, reason string) {
	e.orders().Failed(ctx, &orders.Info{IntTransId: e.sc.ID.String(), UserID: player, RoundID: strconv.FormatInt(betID, 10), TransId: transID}, req, reason)
}

// withUser runs fn under the player's wallet lock.
func (e env) withUser(ctx context.Context, player string, fn func(ctx context.Context)) error {
	return e.sc.Flow.WithUser(ctx, walletflow.ParseUsername(player), func(ctx context.Context) error { fn(ctx); return nil })
}

// ---- users/auth, users/data -----------------------------------------------------------------------

// UsersAuth exchanges a one-time refresh token for a new one plus the player's identity.
func UsersAuth(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	var d authData
	if _, refused := parse(ctx, sc, "/users/auth", body, &d); refused != nil {
		return refused
	}
	u, err := sc.BetcoreState.TakeRefresh(ctx, d.RefreshToken)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|betcore] users/auth redis error: %v", err)
		return reply(vbc.CodeGeneralErr, "General API error", nil)
	}
	if u == nil {
		return reply(vbc.CodeTokenInvalid, "Token is invalid", nil)
	}
	tb := make([]byte, 16)
	if _, err := rand.Read(tb); err != nil {
		return reply(vbc.CodeGeneralErr, "General API error", nil)
	}
	newToken := hex.EncodeToString(tb)
	if err := sc.BetcoreState.SetRefresh(ctx, newToken, *u); err != nil {
		logx.WithContext(ctx).Errorf("[cb|betcore|u=%s] users/auth store token failed: %v", u.PlayerID, err)
		return reply(vbc.CodeGeneralErr, "General API error", nil)
	}
	_ = sc.BetcoreState.SetUserCurrency(ctx, u.PlayerID, u.Currency)
	logx.WithContext(ctx).Infof("[cb|betcore|u=%s] users/auth ok currency=%s", u.PlayerID, u.Currency)
	return reply(vbc.CodeOK, "Success", authValue{RefreshToken: newToken, PartnerUserId: u.PlayerID, CurrencyCode: u.Currency})
}

// UsersData returns the player's balance.
func UsersData(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	var d userData
	if _, refused := parse(ctx, sc, "/users/data", body, &d); refused != nil {
		return refused
	}
	cur := sc.BetcoreState.UserCurrency(ctx, d.PartnerUserId)
	if d.PartnerUserId == "" || cur == "" {
		return reply(vbc.CodeUserNotFound, "User not found", nil)
	}
	bal, err := sc.Flow.BalanceOf(ctx, vbc.Code, d.PartnerUserId, cur)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|betcore|u=%s] users/data balance failed: %v", d.PartnerUserId, err)
		return reply(vbc.CodeGeneralErr, "General API error", nil)
	}
	return reply(vbc.CodeOK, "Success", balanceValue{Balance: strconv.FormatFloat(money.FloorBal(bal.Yuan, 2), 'f', 2, 64)})
}

// ---- payments/make --------------------------------------------------------------------------------

// PaymentsMake acknowledges at once and books the transaction afterwards.
func PaymentsMake(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	var d txData
	e, refused := parse(ctx, sc, "/payments/make", body, &d)
	if refused != nil {
		return refused
	}
	betID, err := d.BetId.Int64()
	if err != nil || betID <= 0 || d.PartnerUserId == "" {
		return reply(vbc.CodeBadRequest, "Invalid request parameters", nil)
	}
	async(ctx, func(ctx context.Context) { e.processTx(ctx, d, betID) })
	return reply(vbc.CodeOK, "Success", nil)
}

// PaymentsMakeList receives a batch of transactions in one JWT; each is booked and accepted on its own, exactly like a single
// payments/make.
func PaymentsMakeList(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	var list []txData
	e, refused := parse(ctx, sc, "/payments/make-list", body, &list)
	if refused != nil {
		return refused
	}
	for _, d := range list {
		if id, err := d.BetId.Int64(); err != nil || id <= 0 || d.PartnerUserId == "" {
			return reply(vbc.CodeBadRequest, "Invalid request parameters", nil)
		}
	}
	for _, d := range list {
		betID, _ := d.BetId.Int64()
		async(ctx, func(ctx context.Context) { e.processTx(ctx, d, betID) })
	}
	return reply(vbc.CodeOK, "Success", nil)
}

// processTx books one transaction under the user lock, then reports the result to BETCORE once the lock is released: accept retries can
// take seconds and must not hold the player's wallet lock.
func (e env) processTx(ctx context.Context, d txData, betID int64) {
	code, msg, ack := e.bookTx(ctx, d, betID)
	value := vbc.AcceptValue{BetId: betID, TransactionType: d.TransactionType}
	if code == vbc.CodeOK || code == vbc.CodeTxExists {
		value = ack
	}
	e.sc.Betcore.Accept(ctx, e.cfg, "/payments/accept", betID, vbc.AcceptReq{ErrorCode: code, Message: msg, Value: value})
}

// bookTx returns the ErrorCode and Message to accept, and the fields to echo when the result is 200 or 103804.
func (e env) bookTx(ctx context.Context, d txData, betID int64) (code int, msg string, ack vbc.AcceptValue) {
	uid := d.PartnerUserId
	ack = vbc.AcceptValue{BetId: betID, TransactionType: d.TransactionType, Amount: d.Amount.String(), TaxAmount: d.TaxAmount.String()}
	transID := fmt.Sprintf("%d-%d", d.TransactionType, betID)
	if d.TransactionType == 1 || d.TransactionType == -2 || d.TransactionType == 4 {
		// ponytail: a payout, payback or jackpot may legitimately repeat on a bet with a new amount, so the amount joins the key; an
		// identical repeat after a payback would read as a duplicate.
		transID += "-" + d.Amount.String()
	}
	ack.PartnerTransactionId = transID

	amount, err := d.Amount.Float64()
	if err != nil || amount < 0 || math.IsNaN(amount) {
		return vbc.CodeBadAmount, "The amount is not correct", ack
	}
	lockErr := e.withUser(ctx, uid, func(ctx context.Context) { code, msg = e.book(ctx, d, betID, transID, amount) })
	if lockErr != nil {
		logx.WithContext(ctx).Errorf("[cb|betcore|u=%s|k=%d] lock failed: %v", uid, betID, lockErr)
		return vbc.CodeAddTxFailed, "Error adding transaction", ack
	}
	return code, msg, ack
}

// book books the transaction; the caller holds the player's lock.
func (e env) book(ctx context.Context, d txData, betID int64, transID string, amount float64) (int, string) {
	uid := d.PartnerUserId
	lg := logx.WithContext(ctx)
	fail := func(err error, what string) (int, string) {
		lg.Errorf("[cb|betcore|u=%s|k=%d] %s failed: %v", uid, betID, what, err)
		e.trackFailure(ctx, uid, betID, transID, d, what+" failed: "+err.Error())
		return vbc.CodeAddTxFailed, "Error adding transaction"
	}

	if existing, _ := e.orders().ByTransID(ctx, uid, transID); existing != nil {
		lg.Infof("[cb|betcore|u=%s|k=%d] duplicate %s", uid, betID, transID)
		return vbc.CodeTxExists, "Transaction already exists"
	}
	rec, err := e.sc.BetcoreState.Bet(ctx, betID)
	if err != nil {
		return fail(err, "load bet")
	}
	lg.Infof("[cb|betcore|u=%s|k=%d] processing type=%d amount=%.4f", uid, betID, d.TransactionType, amount)

	var cur, gk, walletLog string
	var minor int64 // the balance after the transaction
	status := 3

	switch d.TransactionType {
	case -1:
		if rec != nil {
			return vbc.CodeTxExists, "Transaction already exists"
		}
		cur = e.sc.BetcoreState.UserCurrency(ctx, uid)
		if cur == "" {
			return vbc.CodeUserNotFound, "User not found"
		}
		if gk = e.sc.BetcoreState.UserGame(ctx, uid); gk == "" {
			return fail(errors.New("no launched game for player"), "resolve game")
		}
		b, err := e.sc.Flow.BalanceOf(ctx, vbc.Code, uid, cur)
		if err != nil {
			return fail(err, "BalanceV1")
		}
		if units(b.Yuan) < units(amount) {
			return vbc.CodeInsufficient, "Insufficient funds to bet. Please top up your account"
		}
		rsp, err := e.sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: vbc.Code, Username: uid, GameKey: gk, OrderKey: transID,
			RoundNo: strconv.FormatInt(betID, 10), Currency: cur, Amount: amount, At: time.Now()})
		if err != nil {
			return fail(err, "CreateOrder")
		}
		rec = &vbc.Bet{PlayerID: uid, Currency: cur, GameKey: gk, Stake: amount}
		minor, walletLog, status = rsp.Minor, strconv.FormatInt(rsp.OrderID, 10), 1

	case 1, 4: // payout (the absolute total) / jackpot (added onto what is booked)
		if rec == nil || rec.Canceled {
			return vbc.CodeBetNotFound, "Bet transaction not found"
		}
		cur, gk = rec.Currency, rec.GameKey
		total := amount
		if d.TransactionType == 4 && rec.Settled {
			total += rec.Payout
		}
		if rec.Settled {
			if err := e.rollback(ctx, rec, betID); err != nil {
				return fail(err, "RollbackOrder")
			}
		}
		rsp, err := e.sc.Flow.Settle(ctx, walletflow.SettleIn{VenCode: vbc.Code, Username: uid, GameKey: gk, OrderKey: betKey(betID), Currency: cur, Payout: total})
		if err != nil {
			// the rollback above (if any) already took the old payout back; keep the record honest
			if rec.Settled {
				rec.Settled, rec.Payout = false, 0
				_ = e.sc.BetcoreState.SetBet(ctx, betID, rec)
			}
			return fail(err, "SettleOrder")
		}
		if !rec.Settled { // ConfirmValid is write-once; the stake is the valid bet (there is no turnover field)
			if cvErr := e.sc.Flow.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vbc.Code, Username: uid, GameKey: gk, OrderKey: betKey(betID), Valid: rec.Stake}); cvErr != nil {
				lg.Infof("[cb|betcore|u=%s|k=%d] ConfirmValid failed: %v", uid, betID, cvErr)
			}
		}
		rec.Settled, rec.Payout = true, total
		minor, walletLog, amount = rsp.Minor, strconv.FormatInt(rsp.OrderID, 10), total

	case -2: // payback: take the booked payout back, the order returns to unsettled
		if rec == nil || !rec.Settled {
			return vbc.CodeBetNotFound, "Bet transaction not found"
		}
		cur, gk = rec.Currency, rec.GameKey
		if err := e.rollback(ctx, rec, betID); err != nil {
			return fail(err, "RollbackOrder")
		}
		rec.Settled, rec.Payout = false, 0
		status = 1

	case 2: // bet refund
		if rec == nil {
			return vbc.CodeBetNotFound, "Bet transaction not found"
		}
		if rec.Canceled { // already refunded (through rollbacks/make, say): a repeat is a duplicate
			return vbc.CodeTxExists, "Transaction already exists"
		}
		cur, gk = rec.Currency, rec.GameKey
		rsp, err := e.cancelBet(ctx, rec, betID)
		if err != nil {
			return fail(err, "CancelOrder")
		}
		minor, walletLog, status = rsp.Minor, strconv.FormatInt(rsp.OrderID, 10), 2

	default:
		return vbc.CodeRequestDataError, "Request data error"
	}

	rec.Txs = append(rec.Txs, vbc.Tx{TransID: transID, Type: d.TransactionType, Amount: d.Amount.String(), Created: time.Now().Unix()})
	if err := e.saveBet(ctx, betID, rec); err != nil {
		lg.Errorf("[cb|betcore|u=%s|k=%d] save bet record failed: %v", uid, betID, err)
		if d.TransactionType == -1 {
			// the stake is debited but the bet cannot be tracked, so later payouts would find nothing: give the stake back instead of
			// leaving an orphan order.
			if _, cerr := e.cancelBet(ctx, rec, betID); cerr != nil {
				lg.Errorf("[cb|betcore|u=%s|k=%d] compensating CancelOrder failed: %v", uid, betID, cerr)
				e.trackFailure(ctx, uid, betID, transID, d, "compensating CancelOrder failed: "+cerr.Error())
			}
			return vbc.CodeAddTxFailed, "Error adding transaction"
		}
	}
	e.orders().Save(ctx, &orders.Info{
		TransId: transID, OrderID: betKey(betID), UserID: uid, RoundID: strconv.FormatInt(betID, 10), GameID: gk,
		Amount: units(amount), Currency: cur, TransType: strconv.Itoa(d.TransactionType), BalanceNew: minor, IntTransId: e.sc.ID.String(),
		WalletLogId: walletLog, Status: status, CreateTime: time.Now(),
	}, d, nil, "")
	return vbc.CodeOK, "Success"
}

// saveBet writes the bet record, retrying briefly so a Redis blip does not orphan a booked order.
func (e env) saveBet(ctx context.Context, betID int64, rec *vbc.Bet) (err error) {
	for i := 0; i < 3; i++ {
		if err = e.sc.BetcoreState.SetBet(ctx, betID, rec); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

// rollback takes the booked payout back off the wallet order (the amount may be 0).
func (e env) rollback(ctx context.Context, rec *vbc.Bet, betID int64) error {
	_, err := e.sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: vbc.Code, Username: rec.PlayerID, GameKey: rec.GameKey, OrderKey: betKey(betID), Currency: rec.Currency, Amount: rec.Payout})
	return err
}

// cancelBet refunds the stake. A settled order is rolled back first: CancelOrder alone would leave its settle fields stale.
func (e env) cancelBet(ctx context.Context, rec *vbc.Bet, betID int64) (*walletflow.Balance, error) {
	if rec.Settled {
		if err := e.rollback(ctx, rec, betID); err != nil {
			return nil, err
		}
		rec.Settled, rec.Payout = false, 0
		_ = e.sc.BetcoreState.SetBet(ctx, betID, rec)
	}
	rsp, err := e.sc.Flow.Cancel(ctx, walletflow.CancelIn{VenCode: vbc.Code, Username: rec.PlayerID, GameKey: rec.GameKey, OrderKey: betKey(betID), Currency: rec.Currency, Refund: rec.Stake})
	if err != nil {
		return nil, err
	}
	rec.Canceled = true
	if cvErr := e.sc.Flow.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vbc.Code, Username: rec.PlayerID, GameKey: rec.GameKey, OrderKey: betKey(betID), Valid: 0}); cvErr != nil {
		logx.WithContext(ctx).Infof("[cb|betcore|u=%s|k=%d] ConfirmValid(cancel) failed: %v", rec.PlayerID, betID, cvErr)
	}
	return rsp, nil
}

// ---- payments/info, payments/close ----------------------------------------------------------------

// PaymentsInfo lists the transactions booked for a bet.
func PaymentsInfo(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	var d betData
	if _, refused := parse(ctx, sc, "/payments/info", body, &d); refused != nil {
		return refused
	}
	betID, err := d.BetId.Int64()
	if err != nil {
		return reply(vbc.CodeBadRequest, "Invalid request parameters", nil)
	}
	rec, err := sc.BetcoreState.Bet(ctx, betID)
	if err != nil {
		return reply(vbc.CodeGeneralErr, "General API error", nil)
	}
	list := []infoValue{}
	if rec != nil {
		for _, t := range rec.Txs {
			list = append(list, infoValue{BetId: betID, Created: t.Created, PartnerUserId: rec.PlayerID, TransactionId: t.TransID, TransactionType: t.Type, Amount: t.Amount})
		}
	}
	return reply(vbc.CodeOK, "Success", list)
}

// PaymentsClose is only acknowledged: no open or closed state is kept.
func PaymentsClose(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	var d struct {
		BetId  json.Number `json:"BetId"`
		Closed bool        `json:"Closed"`
	}
	if _, refused := parse(ctx, sc, "/payments/close", body, &d); refused != nil {
		return refused
	}
	return reply(vbc.CodeOK, "Success", nil)
}

// ---- rollbacks/make -------------------------------------------------------------------------------

// RollbacksMake refunds a bet by BetId only (BETCORE's automatic refund after a failed make).
func RollbacksMake(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	var d betData
	e, refused := parse(ctx, sc, "/rollbacks/make", body, &d)
	if refused != nil {
		return refused
	}
	betID, err := d.BetId.Int64()
	if err != nil || betID <= 0 {
		return reply(vbc.CodeBadRequest, "Invalid request parameters", nil)
	}
	async(ctx, func(ctx context.Context) {
		code, msg := e.rollbackBet(ctx, betID)
		e.sc.Betcore.Accept(ctx, e.cfg, "/rollbacks/accept", betID, vbc.AcceptReq{ErrorCode: code, Message: msg, Value: vbc.AcceptValue{BetId: betID}})
	})
	return reply(vbc.CodeOK, "Success", nil)
}

func (e env) rollbackBet(ctx context.Context, betID int64) (int, string) {
	rec, err := e.sc.BetcoreState.Bet(ctx, betID)
	if err != nil {
		return vbc.CodeGeneralErr, "General API error"
	}
	if rec == nil { // ponytail: no pending-rollback marker; a rollback racing ahead of its bet is rejected
		return vbc.CodeBetNotFound, "Bet transaction not found"
	}
	code, msg := vbc.CodeGeneralErr, "General API error"
	lockErr := e.withUser(ctx, rec.PlayerID, func(ctx context.Context) {
		var err error
		if rec, err = e.sc.BetcoreState.Bet(ctx, betID); err != nil || rec == nil {
			return
		}
		if rec.Canceled {
			code, msg = vbc.CodeOK, "Success"
			return
		}
		transID := fmt.Sprintf("rb-%d", betID)
		rsp, err := e.cancelBet(ctx, rec, betID)
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|betcore|u=%s|k=%d] rollbacks/make failed: %v", rec.PlayerID, betID, err)
			e.trackFailure(ctx, rec.PlayerID, betID, transID, map[string]int64{"BetId": betID}, "CancelOrder failed: "+err.Error())
			return
		}
		rec.Txs = append(rec.Txs, vbc.Tx{TransID: transID, Type: 2, Amount: strconv.FormatFloat(rec.Stake, 'f', -1, 64), Created: time.Now().Unix()})
		_ = e.sc.BetcoreState.SetBet(ctx, betID, rec)
		e.orders().Save(ctx, &orders.Info{
			TransId: transID, OrderID: betKey(betID), UserID: rec.PlayerID, RoundID: strconv.FormatInt(betID, 10), GameID: rec.GameKey,
			Amount: units(rec.Stake), Currency: rec.Currency, TransType: "rollback", BalanceNew: rsp.Minor, IntTransId: e.sc.ID.String(),
			WalletLogId: strconv.FormatInt(rsp.OrderID, 10), Status: 2, CreateTime: time.Now(),
		}, map[string]int64{"BetId": betID}, nil, "")
		code, msg = vbc.CodeOK, "Success"
	})
	if lockErr != nil {
		return vbc.CodeGeneralErr, "General API error"
	}
	return code, msg
}

// ---- cashback-payments/make -----------------------------------------------------------------------

// CashbackMake books a cashback payment (1) or its cancellation (-1). A cashback has no bet, so it is modelled as a zero-stake wallet
// order keyed "cb-<CashbackId>": payment = create (0) + settle (amount), cancellation = rollback (amount) + cancel. The result goes
// back through /cashback-payments/accept.
func CashbackMake(ctx context.Context, sc *svc.ServiceContext, body []byte) any {
	var d cashbackData
	e, refused := parse(ctx, sc, "/cashback-payments/make", body, &d)
	if refused != nil {
		return refused
	}
	id, err := d.CashbackId.Int64()
	if err != nil || id <= 0 || d.PartnerUserId == "" {
		return reply(vbc.CodeBadRequest, "Invalid request parameters", nil)
	}
	async(ctx, func(ctx context.Context) {
		code, msg := e.processCashback(ctx, d, id)
		value := vbc.CashbackAcceptValue{CashbackId: id, PartnerUserId: d.PartnerUserId}
		if code == vbc.CodeOK || code == vbc.CodeTxExists {
			value.TransactionType, value.Amount, value.TaxAmount = d.TransactionType, d.Amount.String(), d.TaxAmount.String()
			value.PartnerTransactionId = cashbackTransID(d.TransactionType, id)
		}
		e.sc.Betcore.Accept(ctx, e.cfg, "/cashback-payments/accept", id, vbc.AcceptReq{ErrorCode: code, Message: msg, Value: value})
	})
	return reply(vbc.CodeOK, "Success", nil)
}

func cashbackOrderKey(id int64) string { return fmt.Sprintf("cb-%d", id) }

func cashbackTransID(typ int, id int64) string { return fmt.Sprintf("cb%d-%d", typ, id) }

func (e env) processCashback(ctx context.Context, d cashbackData, id int64) (int, string) {
	uid, typ := d.PartnerUserId, d.TransactionType
	amount, err := d.Amount.Float64()
	if err != nil || amount < 0 || math.IsNaN(amount) {
		return vbc.CodeBadAmount, "Amount is not correct"
	}
	if typ != 1 && typ != -1 {
		return vbc.CodeRequestDataError, "Request data error"
	}
	code, msg := vbc.CodeAddTxFailed, "Error adding transaction"
	lockErr := e.withUser(ctx, uid, func(ctx context.Context) { code, msg = e.cashback(ctx, d, id, amount) })
	if lockErr != nil {
		logx.WithContext(ctx).Errorf("[cb|betcore|u=%s|k=cb%d] lock failed: %v", uid, id, lockErr)
		e.trackFailure(ctx, uid, id, cashbackTransID(typ, id), d, "lock failed: "+lockErr.Error())
		return vbc.CodeAddTxFailed, "Error adding transaction"
	}
	return code, msg
}

// cashback books the cashback; the caller holds the player's lock.
func (e env) cashback(ctx context.Context, d cashbackData, id int64, amount float64) (int, string) {
	uid, typ := d.PartnerUserId, d.TransactionType
	lg := logx.WithContext(ctx)
	transID, orderKey := cashbackTransID(typ, id), cashbackOrderKey(id)
	var gk string // typ 1: the player's launched game; typ -1: the game the payment was booked under
	fail := func(err error, what string) (int, string) {
		lg.Errorf("[cb|betcore|u=%s|k=cb%d] %s failed: %v", uid, id, what, err)
		e.trackFailure(ctx, uid, id, transID, d, what+" failed: "+err.Error())
		return vbc.CodeAddTxFailed, "Error adding transaction"
	}

	if existing, _ := e.orders().ByTransID(ctx, uid, transID); existing != nil {
		return vbc.CodeTxExists, "Transaction already exists"
	}
	last, _ := e.orders().LastByOrderID(ctx, uid, orderKey)
	lg.Infof("[cb|betcore|u=%s|k=cb%d] cashback type=%d amount=%.4f", uid, id, typ, amount)

	save := func(minor int64, cur string, orderID int64, status int, amt float64, tid string) {
		e.orders().Save(ctx, &orders.Info{
			TransId: tid, OrderID: orderKey, UserID: uid, RoundID: orderKey, GameID: gk, Amount: units(amt),
			Currency: cur, TransType: "cashback", BalanceNew: minor, IntTransId: e.sc.ID.String(),
			WalletLogId: strconv.FormatInt(orderID, 10), Status: status, CreateTime: time.Now(),
		}, d, nil, "")
	}
	confirmZero := func() {
		if cvErr := e.sc.Flow.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vbc.Code, Username: uid, GameKey: gk, OrderKey: orderKey, Valid: 0}); cvErr != nil {
			lg.Infof("[cb|betcore|u=%s|k=cb%d] ConfirmValid failed: %v", uid, id, cvErr)
		}
	}

	if typ == 1 {
		cur := e.sc.BetcoreState.UserCurrency(ctx, uid)
		if cur == "" {
			return vbc.CodeUserNotFound, "User is not found"
		}
		if gk = e.sc.BetcoreState.UserGame(ctx, uid); gk == "" {
			return fail(errors.New("no launched game for player"), "resolve game")
		}
		if last == nil { // a retry after a failed settle reuses the order already created
			rsp, err := e.sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: vbc.Code, Username: uid, GameKey: gk, OrderKey: orderKey, RoundNo: orderKey, Currency: cur, Amount: 0, At: time.Now()})
			if err != nil {
				return fail(err, "CreateOrder")
			}
			save(rsp.Minor, cur, rsp.OrderID, 1, 0, orderKey)
		}
		rsp, err := e.sc.Flow.Settle(ctx, walletflow.SettleIn{VenCode: vbc.Code, Username: uid, GameKey: gk, OrderKey: orderKey, Currency: cur, Payout: amount})
		if err != nil {
			return fail(err, "SettleOrder")
		}
		confirmZero()
		save(rsp.Minor, cur, rsp.OrderID, 3, amount, transID)
		return vbc.CodeOK, "Success"
	}

	// cancellation
	if last == nil || last.Status == 2 {
		return vbc.CodeRequestDataError, "Request data error"
	}
	gk = last.GameID
	if last.Status == 3 {
		rb, err := e.sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: vbc.Code, Username: uid, GameKey: gk, OrderKey: orderKey, Currency: last.Currency, Amount: money.ToYuan(last.Amount)})
		if err != nil {
			return fail(err, "RollbackOrder")
		}
		// the payout is back and the order is unsettled again: record that, so a retry after a failed CancelOrder skips the rollback
		// instead of repeating it.
		save(rb.Minor, last.Currency, rb.OrderID, 1, 0, fmt.Sprintf("cbu-%d", id))
	}
	rsp, err := e.sc.Flow.Cancel(ctx, walletflow.CancelIn{VenCode: vbc.Code, Username: uid, GameKey: gk, OrderKey: orderKey, Currency: last.Currency, Refund: 0})
	if err != nil {
		return fail(err, "CancelOrder")
	}
	confirmZero()
	save(rsp.Minor, last.Currency, rsp.OrderID, 2, amount, transID)
	return vbc.CodeOK, "Success"
}
