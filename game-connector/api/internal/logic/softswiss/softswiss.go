// Package softswiss holds the logic behind SoftSwiss's wallet callbacks.
//
// SoftSwiss reads the HTTP status: a business failure is 400 and an internal one 500, both with a Twirp-style
// body, so every function returns the finished body, or a vendorhttp.Status for a failure. Each call is signed
// (X-REQUEST-SIGN, HMAC-SHA256 of the raw body); the signature is checked before anything else is touched.
//
// A round's bets and wins arrive in BetWin, possibly several transactions at once. A bet opens a wallet order
// keyed by the transaction id, a win settles the round's latest bet (which can have come in an earlier call),
// and a round sent as finished with no win is settled as a loss. A round left open is queued and closed by
// Round/Finish. Every wallet mutation runs under the player's lock. A rollback that arrives before the bet it
// undoes leaves a marker, so the late bet is skipped instead of debited.
package softswiss

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vss "oa.98ent.com/p9/game-connector/pkg/vendors/softswiss"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	txBet = "bet"
	txWin = "win"

	// SoftSwiss's api_code values (the legacy gateway marks them "verify against the aggregator's status page").
	apiInsufficientFunds = "100"
	apiInvalidRequest    = "400"
	apiForbidden         = "403"
	apiInternal          = "503"

	// A rollback marker outlives the retries of the bet it undoes.
	rollbackMarkerTTL = time.Hour

	// Game ids the promo and grant routes use, as they carry no game of their own.
	promoGame = "Promo"
)

// ---- errors ----

type apiError struct {
	status int
	body   types.SsError
}

func newErr(status int, code, msg, apiCode, apiMsg string) *apiError {
	return &apiError{status: status, body: types.SsError{Code: code, Msg: msg, Meta: types.SsErrorMeta{ApiCode: apiCode, ApiMessage: apiMsg}}}
}

func (e *apiError) out() vendorhttp.Status { return vendorhttp.Status{Code: e.status, Body: e.body} }

func errInvalidRequest(msg string) *apiError {
	return newErr(400, "invalid_argument", msg, apiInvalidRequest, msg)
}

func errInsufficientFunds(balance float64) *apiError {
	e := newErr(400, "invalid_argument", "Not enough funds.", apiInsufficientFunds, "Player has not enough funds to process an action.")
	e.body.Meta.Balance = amountString(balance)
	return e
}

// A bad signature is a 400 with api_code 403, not a 403.
func errBadSignature() *apiError {
	return newErr(400, "invalid_argument", "Forbidden.", apiForbidden, "Forbidden.")
}

func errInternal() *apiError {
	return newErr(500, "internal", "Service is unavailable.", apiInternal, "Service is unavailable.")
}

// BadBody is what a body that is not valid JSON gets. (The legacy gateway checked the signature first, so an
// unsigned bad body got "Forbidden"; the body is parsed before the logic runs here.)
var BadBody = errInvalidRequest("Invalid request body.").out()

// verify loads the secret and checks X-REQUEST-SIGN against the raw body.
func verify(ctx context.Context, sc *svc.ServiceContext) (vss.Config, *apiError) {
	cfg, err := vss.LoadConfig(ctx, sc.VendorCfg)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|softswiss] config unavailable, request refused: %v", err)
		return cfg, errBadSignature()
	}
	if !vss.Verify(vendorhttp.Body(ctx), cfg.SecretKey, vendorhttp.Header(ctx, vss.SignHeader)) {
		return cfg, errBadSignature()
	}
	return cfg, nil
}

// ---- helpers ----

func amountString(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func parseAmount(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// loginName turns SoftSwiss's player id into the platform account name: a mapping saved at launch if there
// is one, else "user<id>" for a numeric id, else the id as it is.
func loginName(ctx context.Context, sc *svc.ServiceContext, playerID string) string {
	if v, err := sc.Redis.GetCtx(ctx, "vendor_user:"+vss.Code+":"+playerID); err == nil && v != "" {
		return v
	}
	if id, err := strconv.ParseInt(playerID, 10, 64); err == nil {
		return "user" + strconv.FormatInt(id, 10)
	}
	return playerID
}

// applyAmount adds or subtracts a decimal-string amount without going through float64, so up to 12
// decimals survive and nothing is rounded.
func applyAmount(balance, amount string, debit bool) string {
	b, ok := new(big.Rat).SetString(balance)
	if !ok {
		return balance
	}
	a, ok := new(big.Rat).SetString(amount)
	if !ok {
		return balance
	}
	if debit {
		b.Sub(b, a)
	} else {
		b.Add(b, a)
	}
	return strings.TrimSuffix(strings.TrimRight(b.FloatString(12), "0"), ".")
}

// displayBalance is before -/+ amount with exact decimal math, for the response only.
func displayBalance(before, amount float64, debit bool) float64 {
	b, _ := new(big.Rat).SetString(amountString(before))
	a, _ := new(big.Rat).SetString(amountString(amount))
	if debit {
		b.Sub(b, a)
	} else {
		b.Add(b, a)
	}
	f, _ := b.Float64()
	return f
}

func roundBetKey(roundID string) string { return "round_bet_" + roundID }

// txResult is what debit and credit hand back to the BetWin loop.
type txResult struct {
	IDCasino string
	At       time.Time
	Balance  float64
	Applied  bool // true only when this call moved money (not an idempotent replay)
}

func resultFromOrder(o *orders.Info) *txResult {
	return &txResult{IDCasino: o.IntTransId, At: o.CreateTime, Balance: money.ToYuan(o.BalanceNew)}
}

// betRef is a bet a following win settles against.
type betRef struct {
	ID     string
	Amount float64
}

// round is the game and round a transaction belongs to.
type round struct{ gameID, roundID string }

// cb is one callback for one player.
type cb struct {
	sc      *svc.ServiceContext
	f       *walletflow.Flow
	account string
}

func newCB(sc *svc.ServiceContext, account string) *cb {
	return &cb{sc: sc, f: sc.Flow, account: account}
}

func (c *cb) tag() string { return "[cb|softswiss|u=" + c.account + "]" }

// known is the player's order for a transaction id, or nil.
func (c *cb) known(ctx context.Context, transID string) *orders.Info {
	o, _ := c.f.Orders().ByTransID(ctx, c.account, transID)
	return o
}

// lock runs fn under the player's wallet lock.
func (c *cb) lock(ctx context.Context, fn func(ctx context.Context) any) (any, *apiError) {
	var out any
	err := c.f.WithUser(ctx, walletflow.ParseUsername(c.account), func(ctx context.Context) error {
		out = fn(ctx)
		return nil
	})
	if err != nil {
		logx.WithContext(ctx).Errorf("%s acquire lock failed: %v", c.tag(), err)
		return nil, errInternal()
	}
	return out, nil
}

// balance reads the player's balance; a player the wallet does not know is a 400.
func (c *cb) balance(ctx context.Context) (*walletflow.Balance, *apiError) {
	b, err := c.f.BalanceOf(ctx, vss.Code, c.account, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("%s balance failed: %v", c.tag(), err)
		return nil, errInvalidRequest("Player not found.")
	}
	return b, nil
}

// balanceIn is balance plus the check that the request is in the player's wallet currency.
func (c *cb) balanceIn(ctx context.Context, currency string) (*walletflow.Balance, *apiError) {
	b, e := c.balance(ctx)
	if e != nil {
		return nil, e
	}
	if currency != b.Currency {
		return nil, errInvalidRequest("Currency does not match the player wallet.")
	}
	return b, nil
}

func (c *cb) currentBalance(ctx context.Context) (float64, bool) {
	b, err := c.f.BalanceOf(ctx, vss.Code, c.account, "")
	if err != nil {
		return 0, false
	}
	return b.Yuan, true
}

// fail records a failed wallet call in the audit table. The Redis order list stays untouched, so the call
// can be retried.
func (c *cb) fail(ctx context.Context, roundID, extTransID string, req any, reason string) {
	c.f.Orders().Failed(ctx, &orders.Info{
		TransId: extTransID, UserID: c.account, RoundID: roundID, IntTransId: c.sc.ID.String(), CreateTime: time.Now(),
	}, req, reason)
}

// info starts an order record; the caller fills in what differs.
func (c *cb) info(transID string, rd round, ccy, transType string, status int, at time.Time) *orders.Info {
	return &orders.Info{
		TransId: transID, OrderID: transID, UserID: c.account, RoundID: rd.roundID, GameID: rd.gameID, GameKey: rd.gameID,
		Currency: ccy, TransType: transType, Status: status, IntTransId: c.sc.ID.String(), CreateTime: at, UpdateTime: at,
	}
}

// ---- Player/Balance ----

func PlayerBalance(ctx context.Context, sc *svc.ServiceContext, req *types.SsBalanceReq) any {
	if _, e := verify(ctx, sc); e != nil {
		return e.out()
	}
	if req.PlayerId == "" || req.Currency == "" {
		return errInvalidRequest("player_id and currency are required.").out()
	}
	c := newCB(sc, loginName(ctx, sc, req.PlayerId))
	b, e := c.balanceIn(ctx, req.Currency)
	if e != nil {
		return e.out()
	}
	return types.SsBalanceRes{Balance: amountString(b.Yuan)}
}

// ---- Round/BetWin ----

func RoundBetWin(ctx context.Context, sc *svc.ServiceContext, req *types.SsBetWinReq) any {
	if _, e := verify(ctx, sc); e != nil {
		return e.out()
	}
	if e := validateBetWin(req); e != nil {
		return e.out()
	}
	c := newCB(sc, loginName(ctx, sc, req.PlayerId))

	// Idempotency fast path, outside the lock: every transaction was already processed.
	if r := c.replayBetWin(ctx, req); r != nil {
		return *r
	}
	b, e := c.balanceIn(ctx, req.Currency)
	if e != nil {
		return e.out()
	}

	// Cheap pre-check: walk the transactions in order and refuse early when a bet would overdraw. The wallet
	// service stays the authority.
	running := b.Yuan
	for _, tx := range req.Transactions {
		if c.known(ctx, tx.Id) != nil {
			continue
		}
		amount := parseAmount(tx.Amount)
		switch tx.Type {
		case txBet:
			if running < amount {
				return errInsufficientFunds(b.Yuan).out()
			}
			running -= amount
		case txWin:
			running += amount
		}
	}

	out, lerr := c.lock(ctx, func(ctx context.Context) any { return c.betWin(ctx, req, b) })
	if lerr != nil {
		return lerr.out()
	}
	return out
}

// betWin applies the transactions in the order given, all or nothing for the bets.
func (c *cb) betWin(ctx context.Context, req *types.SsBetWinReq, b *walletflow.Balance) any {
	if r := c.replayBetWin(ctx, req); r != nil { // re-check inside the lock
		return *r
	}
	rd := round{gameID: req.GameId, roundID: req.RoundId}
	results := make([]types.SsBetWinResTx, 0, len(req.Transactions))
	var applied []betRef
	var last *betRef
	hasWin := false
	display := amountString(b.Yuan)

	for _, tx := range req.Transactions {
		var res *txResult
		var e *apiError
		switch tx.Type {
		case txBet:
			res, e = c.debit(ctx, rd, tx, b.Currency, req.Finished, req.PlayerId)
			hasWin = false
		case txWin:
			if last == nil {
				last = c.roundBet(ctx, req.RoundId) // the bet came in an earlier request
			}
			res, e = c.credit(ctx, rd, tx, b.Currency, last)
			hasWin = true
		default:
			e = errInvalidRequest(fmt.Sprintf("Unknown transaction type: %s.", tx.Type))
		}
		if e != nil {
			c.compensate(ctx, req, rd, b.Currency, applied) // undo what this request already applied
			return e.out()
		}
		if tx.Type == txBet {
			ref := betRef{ID: tx.Id, Amount: parseAmount(tx.Amount)}
			last = &ref
			if res.Applied {
				applied = append(applied, ref)
			}
		}
		if res.Applied {
			display = applyAmount(display, tx.Amount, tx.Type == txBet)
		}
		results = append(results, types.SsBetWinResTx{Id: tx.Id, IdCasino: res.IDCasino, ProcessedAt: stamp(res.At), BonusAmount: "0"})
	}

	// A finished round whose last transaction is a bet has lost: settle that bet with no payout.
	if req.Finished && last != nil && !hasWin {
		if _, err := c.f.Settle(ctx, walletflow.SettleIn{
			VenCode: vss.Code, Username: c.account, GameKey: req.GameId, OrderKey: last.ID, Currency: b.Currency, Payout: 0,
		}); err != nil {
			// ponytail: legacy answered 500 when the order was already settled although it logged this as an
			// idempotent hit; it is treated as done here.
			if !isSettled(err) {
				logx.WithContext(ctx).Errorf("%s BetWin settle failed txn=%s: %v", c.tag(), last.ID, err)
				c.fail(ctx, req.RoundId, last.ID, req, "SettleOrder failed: "+err.Error())
				return errInternal().out()
			}
		} else if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{
			VenCode: vss.Code, Username: c.account, GameKey: req.GameId, OrderKey: last.ID, Valid: last.Amount,
		}); err != nil {
			logx.WithContext(ctx).Infof("%s BetWin confirm valid failed (ignored) round=%s: %v", c.tag(), req.RoundId, err)
		}
	}

	return types.SsBetWinRes{RoundIdCasino: req.RoundId, Transactions: results, Balance: display}
}

// isSettled: the wallet says the order is already settled, which every settle treats as done.
func isSettled(err error) bool { return errors.Is(err, wallet.ErrInvalidOrderStatus) }

// debit opens a wallet order for a bet. A bet already processed returns its first result.
func (c *cb) debit(ctx context.Context, rd round, tx types.SsBetWinTx, ccy string, finished bool, playerID string) (*txResult, *apiError) {
	if o := c.known(ctx, tx.Id); o != nil {
		return resultFromOrder(o), nil
	}
	amount := parseAmount(tx.Amount)
	now := time.Now()

	// A rollback for this bet arrived first: the bet must stay cancelled, so it is not debited. Answer with a
	// valid response and remember the outcome.
	if c.sc.SoftSwiss.RollbackMarked(ctx, c.account, tx.Id) {
		bal, _ := c.currentBalance(ctx)
		o := c.info(tx.Id, rd, ccy, "rollback", orders.StatusCancelled, now)
		o.Amount, o.Balance, o.BalanceNew = money.FloorMinor(amount, 4), money.ToMinor(bal), money.ToMinor(bal)
		c.f.Orders().Save(ctx, o, tx, types.SsBalanceRes{Balance: amountString(bal)}, "")
		_ = c.sc.SoftSwiss.ClearRollback(ctx, c.account, tx.Id)
		return &txResult{IDCasino: o.IntTransId, At: now, Balance: bal}, nil
	}

	r, err := c.f.Bet(ctx, walletflow.BetIn{
		VenCode: vss.Code, Username: c.account, GameKey: rd.gameID, OrderKey: tx.Id, RoundNo: rd.roundID,
		Currency: ccy, Amount: amount, At: now,
	})
	if err != nil {
		logx.WithContext(ctx).Errorf("%s BetWin create order failed txn=%s: %v", c.tag(), tx.Id, err)
		c.fail(ctx, rd.roundID, tx.Id, tx, "CreateOrder failed: "+err.Error())
		if walletflow.IsInsufficientBalance(err) { // a concurrent debit passed the pre-check, the wallet refused this one
			bal, _ := c.currentBalance(ctx)
			return nil, errInsufficientFunds(bal)
		}
		return nil, errInternal()
	}

	o := c.info(tx.Id, rd, ccy, txBet, orders.StatusOpen, now)
	o.Amount, o.BalanceNew, o.WalletLogId = money.FloorMinor(amount, 4), r.Minor, strconv.FormatInt(r.OrderID, 10)
	rsp := types.SsBalanceRes{Balance: amountString(r.Yuan)}
	c.f.Orders().Save(ctx, o, tx, rsp, "")

	// Remember the round's latest bet, so a win in a later request can settle against it.
	rb := c.info(roundBetKey(rd.roundID), rd, ccy, txBet, orders.StatusOpen, now)
	rb.OrderID, rb.Amount = tx.Id, money.FloorMinor(amount, 4)
	c.f.Orders().Save(ctx, rb, tx, rsp, "")

	if !finished {
		// Round/Finish closes the round if no win ever comes.
		if err := c.sc.SoftSwiss.EnqueueBet(ctx, playerID, rd.roundID, vss.PendingBet{
			VenCode: vss.Code, GameTypeID: rd.gameID, TransferNo: tx.Id, RoundNo: rd.roundID, LoginName: c.account,
			BetAmount: amount, WinAmount: amount, PayoutAmount: amount,
		}); err != nil {
			logx.WithContext(ctx).Errorf("%s queue pending bet failed round=%s: %v", c.tag(), rd.roundID, err)
		}
	}
	return &txResult{IDCasino: o.IntTransId, At: now, Balance: r.Yuan, Applied: true}, nil
}

// credit pays a win. A win is processed even when its bet is not known (bet == nil): an empty order is
// opened for it first.
func (c *cb) credit(ctx context.Context, rd round, tx types.SsBetWinTx, ccy string, bet *betRef) (*txResult, *apiError) {
	if o := c.known(ctx, tx.Id); o != nil {
		return resultFromOrder(o), nil
	}
	amount := parseAmount(tx.Amount)
	now := time.Now()

	if c.sc.SoftSwiss.RollbackMarked(ctx, c.account, tx.Id) {
		bal, ok := c.currentBalance(ctx)
		if !ok {
			return nil, errInternal()
		}
		o := c.info(tx.Id, rd, ccy, "rollback", orders.StatusCancelled, now)
		o.Amount, o.Balance, o.BalanceNew = money.FloorMinor(amount, 4), money.ToMinor(bal), money.ToMinor(bal)
		c.f.Orders().Save(ctx, o, tx, types.SsBalanceRes{Balance: amountString(bal)}, "")
		_ = c.sc.SoftSwiss.ClearRollback(ctx, c.account, tx.Id)
		return &txResult{IDCasino: o.IntTransId, At: now, Balance: bal}, nil
	}

	transferNo, betAmount := tx.Id, 0.0
	if bet != nil {
		transferNo, betAmount = bet.ID, bet.Amount
	} else if _, err := c.f.Bet(ctx, walletflow.BetIn{
		VenCode: vss.Code, Username: c.account, GameKey: rd.gameID, OrderKey: tx.Id, RoundNo: rd.roundID,
		Currency: ccy, Amount: 0, At: now,
	}); err != nil {
		logx.WithContext(ctx).Errorf("%s win with no bet: create order failed txn=%s: %v", c.tag(), tx.Id, err)
		c.fail(ctx, rd.roundID, tx.Id, tx, "credit CreateOrder failed: "+err.Error())
		return nil, errInternal()
	}

	before, ok := c.currentBalance(ctx)
	if !ok {
		return nil, errInternal()
	}
	s, err := c.f.Settle(ctx, walletflow.SettleIn{
		VenCode: vss.Code, Username: c.account, GameKey: rd.gameID, OrderKey: transferNo, Currency: ccy, Payout: amount,
	})
	if err != nil {
		if isSettled(err) { // the order was settled meanwhile: idempotent success
			bal, ok := c.currentBalance(ctx)
			if !ok {
				return nil, errInternal()
			}
			logx.WithContext(ctx).Infof("%s win settle idempotent hit txn=%s balance=%v", c.tag(), tx.Id, bal)
			return &txResult{IDCasino: c.sc.ID.String(), At: now, Balance: bal}, nil
		}
		logx.WithContext(ctx).Errorf("%s win settle failed txn=%s: %v", c.tag(), tx.Id, err)
		c.fail(ctx, rd.roundID, tx.Id, tx, "SettleOrder failed: "+err.Error())
		return nil, errInternal()
	}

	o := c.info(tx.Id, rd, ccy, "settle", orders.StatusSettled, now)
	o.Amount, o.BalanceNew, o.WalletLogId = money.FloorMinor(amount, 4), s.Minor, strconv.FormatInt(s.OrderID, 10)
	c.f.Orders().Save(ctx, o, tx, types.SsBalanceRes{Balance: amountString(s.Yuan)}, "")

	if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{
		VenCode: vss.Code, Username: c.account, GameKey: rd.gameID, OrderKey: transferNo, Valid: betAmount,
	}); err != nil {
		logx.WithContext(ctx).Infof("%s win confirm valid failed (ignored) txn=%s: %v", c.tag(), transferNo, err)
	}
	return &txResult{IDCasino: o.IntTransId, At: now, Balance: displayBalance(before, amount, false), Applied: true}, nil
}

// compensate cancels the bets this request already applied (newest first) when a later transaction fails.
// A win that was already paid cannot be undone from here.
func (c *cb) compensate(ctx context.Context, req any, rd round, ccy string, applied []betRef) {
	for i := len(applied) - 1; i >= 0; i-- {
		bet := applied[i]
		if _, err := c.f.Cancel(ctx, walletflow.CancelIn{
			VenCode: vss.Code, Username: c.account, GameKey: rd.gameID, OrderKey: bet.ID, Currency: ccy, Refund: bet.Amount,
		}); err != nil {
			logx.WithContext(ctx).Errorf("%s BetWin compensate cancel failed txn=%s: %v", c.tag(), bet.ID, err)
			c.fail(ctx, rd.roundID, bet.ID, req, "compensate CancelOrder failed: "+err.Error())
		}
		// ponytail: the cached order of the bet stays, so SoftSwiss's retry of the request replays the cancelled
		// bet instead of starting clean (a TODO in the legacy code; the order store has no delete).
	}
}

// roundBet is the latest bet saved for the round, or nil.
func (c *cb) roundBet(ctx context.Context, roundID string) *betRef {
	o := c.known(ctx, roundBetKey(roundID))
	if o == nil {
		return nil
	}
	return &betRef{ID: o.OrderID, Amount: money.ToYuan(o.Amount)}
}

// validateBetWin applies the spec's amount rules before anything is touched.
func validateBetWin(req *types.SsBetWinReq) *apiError {
	if len(req.Transactions) == 0 {
		return errInvalidRequest("Transactions must not be empty.")
	}
	for _, tx := range req.Transactions {
		amount, err := strconv.ParseFloat(tx.Amount, 64)
		if err != nil || amount < 0 {
			return errInvalidRequest(fmt.Sprintf("Invalid amount for transaction %s.", tx.Id))
		}
		switch tx.Type {
		case txBet:
			if amount <= 0 {
				return errInvalidRequest(fmt.Sprintf("Bet amount must be greater than 0 (transaction %s).", tx.Id))
			}
		case txWin:
			// A zero win is only valid when the jackpot contribution is above zero.
			if amount == 0 && !hasJackpotContribution(tx.JackpotDetails) {
				return errInvalidRequest(fmt.Sprintf("Win amount of 0 requires a jackpot contribution (transaction %s).", tx.Id))
			}
		default:
			return errInvalidRequest(fmt.Sprintf("Unknown transaction type: %s.", tx.Type))
		}
	}
	return nil
}

func hasJackpotContribution(d *types.SsJackpotDetails) bool {
	if d == nil {
		return false
	}
	v, err := strconv.ParseFloat(d.TotalContribution, 64)
	return err == nil && v > 0
}

// replayBetWin rebuilds the original answer when every transaction of the request was already processed.
func (c *cb) replayBetWin(ctx context.Context, req *types.SsBetWinReq) *types.SsBetWinRes {
	results := make([]types.SsBetWinResTx, 0, len(req.Transactions))
	var balance float64
	for _, tx := range req.Transactions {
		o := c.known(ctx, tx.Id)
		if o == nil {
			return nil
		}
		res := resultFromOrder(o)
		balance = res.Balance
		results = append(results, types.SsBetWinResTx{Id: tx.Id, IdCasino: res.IDCasino, ProcessedAt: stamp(res.At), BonusAmount: "0"})
	}
	return &types.SsBetWinRes{RoundIdCasino: req.RoundId, Transactions: results, Balance: amountString(balance)}
}

// ---- Round/Finish ----

// RoundFinish settles, as a loss, the bet a round left open.
func RoundFinish(ctx context.Context, sc *svc.ServiceContext, req *types.SsFinishReq) any {
	if _, e := verify(ctx, sc); e != nil {
		return e.out()
	}
	if req.PlayerId == "" || req.Currency == "" || req.RoundId == "" {
		return errInvalidRequest("player_id, currency and round_id are required.").out()
	}
	c := newCB(sc, loginName(ctx, sc, req.PlayerId))
	b, e := c.balanceIn(ctx, req.Currency)
	if e != nil {
		return e.out()
	}
	// ponytail: the legacy handler did not lock the player here; a wallet mutation must.
	out, lerr := c.lock(ctx, func(ctx context.Context) any { return c.finishRound(ctx, req, b) })
	if lerr != nil {
		return lerr.out()
	}
	return out
}

func (c *cb) finishRound(ctx context.Context, req *types.SsFinishReq, b *walletflow.Balance) any {
	bet, err := c.sc.SoftSwiss.PendingBet(ctx, req.PlayerId, req.RoundId)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s Finish: no pending bet for round %s: %v", c.tag(), req.RoundId, err)
		return errInternal().out()
	}
	rd := round{gameID: bet.GameTypeID, roundID: req.RoundId}

	s, err := c.f.Settle(ctx, walletflow.SettleIn{
		VenCode: vss.Code, Username: c.account, GameKey: bet.GameTypeID, OrderKey: bet.TransferNo, Currency: b.Currency, Payout: 0,
	})
	if err != nil {
		// ponytail: legacy answered 500 for an already settled order although it logged this as an idempotent
		// hit; it is success here, and the queue entry is cleared so a retry does not hit it again.
		if isSettled(err) {
			_ = c.sc.SoftSwiss.DequeueBet(ctx, req.PlayerId, req.RoundId)
			return types.SsBalanceRes{Balance: amountString(b.Yuan)}
		}
		logx.WithContext(ctx).Errorf("%s Finish settle failed txn=%s: %v", c.tag(), bet.TransferNo, err)
		c.fail(ctx, req.RoundId, bet.TransferNo, req, "SettleOrder failed: "+err.Error())
		return errInternal().out()
	}

	o := c.info(bet.TransferNo, rd, b.Currency, "settle", orders.StatusSettled, time.Now())
	o.Amount, o.BalanceNew, o.WalletLogId = money.FloorMinor(bet.BetAmount, 4), s.Minor, strconv.FormatInt(s.OrderID, 10)
	rsp := types.SsBalanceRes{Balance: amountString(s.Yuan)}
	c.f.Orders().Save(ctx, o, req, rsp, "")

	if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{
		VenCode: vss.Code, Username: c.account, GameKey: bet.GameTypeID, OrderKey: bet.TransferNo, Valid: bet.BetAmount,
	}); err != nil {
		logx.WithContext(ctx).Infof("%s Finish confirm valid failed (ignored) round=%s: %v", c.tag(), req.RoundId, err)
	}
	if err := c.sc.SoftSwiss.DequeueBet(ctx, req.PlayerId, req.RoundId); err != nil {
		logx.WithContext(ctx).Errorf("%s Finish dequeue failed round=%s: %v", c.tag(), req.RoundId, err)
	}
	return types.SsBalanceRes{Balance: amountString(b.Yuan)}
}

// ---- Round/Rollback ----

// GameCat is the category lookup. A variable because sc.Catalog is a concrete type tests cannot fake.
var GameCat = func(ctx context.Context, sc *svc.ServiceContext, gameKey string) (int64, error) {
	return sc.Catalog.GameCat(ctx, gameKey, vss.Code)
}

// RoundRollback undoes transactions. Each rollback is idempotent on its own id, so a retry after a failure in
// the middle replays the finished ones and goes on.
func RoundRollback(ctx context.Context, sc *svc.ServiceContext, req *types.SsRollbackReq) any {
	if _, e := verify(ctx, sc); e != nil {
		return e.out()
	}
	if req.PlayerId == "" || req.Currency == "" || req.RoundId == "" || len(req.Transactions) == 0 {
		return errInvalidRequest("player_id, currency, round_id and transactions are required.").out()
	}
	for _, tx := range req.Transactions {
		if tx.Id == "" || tx.OriginalId == "" {
			return errInvalidRequest("Each transaction needs id and original_id.").out()
		}
	}
	c := newCB(sc, loginName(ctx, sc, req.PlayerId))
	out, lerr := c.lock(ctx, func(ctx context.Context) any { return c.rollback(ctx, req) })
	if lerr != nil {
		return lerr.out()
	}
	return out
}

func (c *cb) rollback(ctx context.Context, req *types.SsRollbackReq) any {
	b, e := c.balanceIn(ctx, req.Currency)
	if e != nil {
		return e.out()
	}
	rd := round{gameID: req.GameId, roundID: req.RoundId}
	results := make([]types.SsRollbackResTx, 0, len(req.Transactions))
	balance := b.Yuan

	for _, tx := range req.Transactions {
		key := "rollback_" + tx.Id
		if o := c.known(ctx, key); o != nil { // same rollback id: the original result
			balance = money.ToYuan(o.BalanceNew)
			results = append(results, types.SsRollbackResTx{Id: tx.Id, IdCasino: o.IntTransId, ProcessedAt: stamp(o.CreateTime)})
			continue
		}
		now := time.Now()
		sfid := c.sc.ID.String()
		orig := c.known(ctx, tx.OriginalId)

		switch {
		case orig == nil:
			// The original has not arrived yet. Leave a marker so that when it shows up late it is skipped
			// instead of undoing this rollback. The answer is a normal success.
			if err := c.sc.SoftSwiss.MarkRollback(ctx, c.account, tx.OriginalId, rollbackMarkerTTL); err != nil {
				logx.WithContext(ctx).Errorf("%s Rollback mark failed original=%s: %v", c.tag(), tx.OriginalId, err)
				return errInternal().out()
			}

		case orig.Status == orders.StatusCancelled:
			// Already cancelled: nothing to do.

		case orig.Status == orders.StatusOpen:
			// A bet: refund it. The refund never depends on funds.
			r, err := c.f.Cancel(ctx, walletflow.CancelIn{
				VenCode: vss.Code, Username: c.account, GameKey: req.GameId, OrderKey: tx.OriginalId, Currency: b.Currency,
				Refund: money.ToYuan(orig.Amount),
			})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s Rollback cancel failed original=%s: %v", c.tag(), tx.OriginalId, err)
				c.fail(ctx, req.RoundId, tx.Id, tx, "CancelOrder failed: "+err.Error())
				return errInternal().out()
			}
			balance = r.Yuan
			// Mark the original cancelled, so a delayed BetWin replay stays cancelled.
			o := *orig
			o.Status, o.TransType, o.BalanceNew, o.IntTransId, o.WalletLogId = orders.StatusCancelled, "rollback", r.Minor, sfid, strconv.FormatInt(r.OrderID, 10)
			c.f.Orders().Save(ctx, &o, tx, types.SsBalanceRes{Balance: amountString(r.Yuan)}, "")

		default:
			// A paid win: take it back, as far as the balance reaches, then close the order.
			// ponytail: the legacy call sequence (rollback, then cancel) is kept, but it addressed the wallet
			// order by the rollback's own id and refunded "the balance after the rollback", which would credit
			// the player's whole balance. The order is addressed by the round's bet (or the win, for a win
			// that had no bet) and only the stake is refunded. Needs SoftSwiss's rollback acceptance test.
			deduct := money.ToYuan(orig.Amount)
			if deduct > balance {
				deduct = balance
			}
			orderKey, stake := tx.OriginalId, 0.0
			if bet := c.roundBet(ctx, req.RoundId); bet != nil {
				orderKey, stake = bet.ID, bet.Amount
			}
			if deduct > 0 {
				cat, err := GameCat(ctx, c.sc, req.GameId)
				if err != nil {
					logx.WithContext(ctx).Errorf("%s Rollback game category failed game=%s: %v", c.tag(), req.GameId, err)
					return errInternal().out()
				}
				if _, err := c.f.Rollback(ctx, walletflow.RollbackIn{
					VenCode: vss.Code, Username: c.account, GameKey: req.GameId, OrderKey: orderKey, Currency: b.Currency,
					Category: cat, Amount: deduct,
				}); err != nil {
					logx.WithContext(ctx).Errorf("%s Rollback of win failed original=%s: %v", c.tag(), tx.OriginalId, err)
					c.fail(ctx, req.RoundId, tx.Id, tx, "RollbackOrder failed: "+err.Error())
					return errInternal().out()
				}
				r, err := c.f.Cancel(ctx, walletflow.CancelIn{
					VenCode: vss.Code, Username: c.account, GameKey: req.GameId, OrderKey: orderKey, Currency: b.Currency, Refund: stake,
				})
				if err != nil {
					logx.WithContext(ctx).Errorf("%s Rollback cancel after win rollback failed original=%s: %v", c.tag(), tx.OriginalId, err)
					c.fail(ctx, req.RoundId, tx.Id, tx, "CancelOrder failed: "+err.Error())
					return errInternal().out()
				}
				balance = r.Yuan
			}
			// Mark the original rolled back, so a retry does not deduct twice.
			o := *orig
			o.Status, o.TransType, o.BalanceNew, o.UpdateTime = orders.StatusCancelled, "rollback", money.ToMinor(balance), now
			c.f.Orders().Save(ctx, &o, tx, types.SsBalanceRes{Balance: amountString(balance)}, "")
		}

		// Record this rollback, so a retry of the same id replays the same result.
		rec := c.info(key, rd, b.Currency, "rollback", orders.StatusCancelled, now)
		rec.OrderID, rec.BalanceNew, rec.IntTransId = tx.Id, money.ToMinor(balance), sfid
		c.f.Orders().Save(ctx, rec, tx, types.SsBalanceRes{Balance: amountString(balance)}, "")
		results = append(results, types.SsRollbackResTx{Id: tx.Id, IdCasino: sfid, ProcessedAt: stamp(now)})
	}
	return types.SsRollbackRes{Balance: amountString(balance), RoundIdCasino: req.RoundId, Transactions: results}
}
