// Package ka holds the logic behind KA Gaming's wallet callbacks (start, balance, play, credit, revoke, end). Every answer is
// HTTP 200 {status, statusCode, ...}; statusCode 0 is success. Amounts are integer cents.
//
// A play is one transaction per (transactionId, round) and a credit one per (transactionId, creditIndex); a repeat is answered
// with the balance its first answer left. Every call is signed with ?hash=HMAC-SHA256(secret, body).
package ka

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vka "oa.98ent.com/p9/game-connector/pkg/vendors/ka"

	"github.com/zeromicro/go-zero/core/logx"
)

// KA's status codes.
const (
	statusOK                  = 0
	statusError               = 1
	statusMissingParam        = 2
	statusHashInvalid         = 3
	statusPlayerMismatch      = 4
	statusPlayerDataMismatch  = 5
	statusInvalidToken        = 100
	statusInsufficientBalance = 200
	statusBetRejected         = 201
	statusCreditRejected      = 301
	statusRevokeNotFound      = 400
	statusRevokeRejected      = 401
)

type common struct {
	Status     string `json:"status"`
	StatusCode int    `json:"statusCode"`
}

func fail(code int, msg string) common { return common{Status: msg, StatusCode: code} }

var success = common{Status: "success", StatusCode: statusOK}

type startRsp struct {
	common
	PlayerID  string `json:"playerId"`
	SessionID string `json:"sessionId"`
	Balance   int64  `json:"balance"`
	Currency  string `json:"currency"`
}

type balanceRsp struct {
	common
	Balance int64 `json:"balance"`
}

// BadBody is what a body that is not JSON gets.
var BadBody any = fail(statusMissingParam, "bad json")

// cents is a balance in yuan as the integer cents KA speaks.
func cents(yuan float64) int64 { return money.FloorMinor(yuan, 2) }

func centsToYuan(c int64) float64 { return float64(c) / 100 }

// authorized checks the hash of the raw body against the vendor's secret.
func authorized(ctx context.Context, sc *svc.ServiceContext) bool {
	cfg, err := vendorcfg.Load[vka.Config](ctx, sc.VendorCfg, vka.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|ka] config unavailable, request refused: %v", err)
		return false
	}
	return vka.HashOK(vendorhttp.Query(ctx, "hash"), vendorhttp.Body(ctx), cfg.SecretKey)
}

var hashInvalid = fail(statusHashInvalid, "invalid hash")

// Start checks the launch token and answers the player's balance.
func Start(ctx context.Context, sc *svc.ServiceContext, req *types.KaCommonReq) any {
	if !authorized(ctx, sc) {
		return hashInvalid
	}
	l := logx.WithContext(ctx)
	sess, err := sc.KATokens.Find(ctx, req.Token)
	if err != nil {
		l.Errorf("[cb|ka|u=%s] start token lookup failed: %v", req.PartnerPlayerId, err)
		return fail(statusInvalidToken, "invalid token")
	}
	if sess == nil {
		return fail(statusInvalidToken, "invalid or already used token")
	}
	if sess.PlayerID != req.PartnerPlayerId || sess.GameID != req.GameId {
		return fail(statusPlayerDataMismatch, "player/game mismatch")
	}
	bal, err := sc.Flow.BalanceOf(ctx, vka.Code, req.PartnerPlayerId, req.Currency)
	if err != nil {
		l.Errorf("[cb|ka|u=%s] start balance failed: %v", req.PartnerPlayerId, err)
		return fail(statusPlayerMismatch, "player not found")
	}
	return startRsp{common: success, PlayerID: req.PartnerPlayerId, SessionID: req.SessionId, Balance: cents(bal.Yuan), Currency: req.Currency}
}

// Balance answers the player's balance.
func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.KaCommonReq) any {
	if !authorized(ctx, sc) {
		return hashInvalid
	}
	bal, err := sc.Flow.BalanceOf(ctx, vka.Code, req.PartnerPlayerId, req.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|ka|u=%s] balance failed: %v", req.PartnerPlayerId, err)
		return fail(statusPlayerMismatch, "player not found")
	}
	return balanceRsp{common: success, Balance: cents(bal.Yuan)}
}

// End acknowledges a finished game session; no wallet action.
func End(ctx context.Context, sc *svc.ServiceContext, req *types.KaCommonReq) any {
	if !authorized(ctx, sc) {
		return hashInvalid
	}
	return success
}

var (
	errHash     = errors.New("ka: invalid hash")
	errNotFound = errors.New("ka: transaction not found")
	errFunds    = errors.New("ka: insufficient balance")
)

// Wallet is KA's side of a money callback (handler/callback.Vendor): the hash check and the replies. Op is "play",
// "credit" or "revoke"; their failures are told apart.
type Wallet[Req any] struct{ Op string }

func (Wallet[Req]) Open(ctx context.Context, sc *svc.ServiceContext, req *Req) (*Req, error) {
	if !authorized(ctx, sc) {
		return nil, errHash
	}
	return req, nil
}

func (w Wallet[Req]) Reply(_ context.Context, _ *Req, res callback.Result, err error) any {
	switch {
	case errors.Is(err, errHash):
		return hashInvalid
	case errors.Is(err, errNotFound):
		return fail(statusRevokeNotFound, "transaction not found")
	case errors.Is(err, callback.ErrLock):
		return fail(statusError, "lock failed")
	case errors.Is(err, errFunds):
		return balanceRsp{common: fail(statusInsufficientBalance, "insufficient balance"), Balance: cents(res.Before.Yuan)}
	case err != nil:
		switch {
		case w.Op == "credit":
			return fail(statusCreditRejected, "credit rejected")
		case w.Op == "revoke":
			return fail(statusRevokeRejected, "cannot revoke")
		case errors.Is(err, callback.ErrNoPlayer):
			return fail(statusPlayerMismatch, "player not found")
		case errors.Is(err, callback.ErrSettle):
			return fail(statusError, "settle failed")
		}
		return fail(statusBetRejected, "bet rejected")
	case res.Duplicate: // a repeat gets the balance its first answer left (stored in cents)
		return balanceRsp{common: success, Balance: res.Row.BalanceNew}
	}
	return balanceRsp{common: success, Balance: cents(res.After.Yuan)}
}

// event is what play and credit have in common: a bet at the call's timestamp, with a repeat answered before and
// while waiting for the player's lock.
func event(player, transID, round, game, currency string, timestamp int64, request any) callback.Event {
	return callback.Event{
		Vendor: vka.Code, Account: player, Key: transID, OrderKey: transID, RoundID: round, RoundNo: round, GameKey: game, Currency: currency,
		At: time.UnixMilli(timestamp), Request: request, FastDuplicate: true,
	}
}

// Play is a spin's bet and win in one call. A free-game round takes no bet (the bet is informational).
func Play(ctx context.Context, sc *svc.ServiceContext, req *types.KaPlayReq) (callback.Result, error) {
	betCents := req.BetAmount
	if req.FreeGames {
		betCents = 0
	}
	bet, win := centsToYuan(betCents), centsToYuan(req.WinAmount)
	stake := money.ToMinor(bet)
	e := event(req.PartnerPlayerId, fmt.Sprintf("%s_%d", req.TransactionId, req.Round), strconv.Itoa(req.Round), req.GameId, req.Currency, req.Timestamp, req)
	e.Amount, e.ReadBalance = stake, true
	e.BeforeMoney = func(_ context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if bal.Yuan < bet {
			return callback.Fill{}, errFunds
		}
		return callback.Fill{}, nil
	}
	settle := e
	settle.Amount, settle.Valid, settle.ReadBalance, settle.BeforeMoney = money.ToMinor(win), &stake, false, nil
	settle.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.Amount, row.GameKey, row.GameID = "play", req.WinAmount-betCents, "", req.GameId
		row.Balance, row.BalanceNew = cents(res.Before.Yuan), cents(res.After.Yuan)
	}
	return sc.Callback.Then(ctx, e, settle, callback.Keep)
}

// Credit is a bonus-game payout on top of the base game. The wallet pays out only against an order, so a zero-stake one is
// opened first, and the valid bet is 0.
func Credit(ctx context.Context, sc *svc.ServiceContext, req *types.KaCreditReq) (callback.Result, error) {
	round := fmt.Sprintf("credit%d", req.CreditIndex)
	e := event(req.PartnerPlayerId, fmt.Sprintf("%s_%s", req.TransactionId, round), round, req.GameId, req.Currency, req.Timestamp, req)
	settle := e
	none := int64(0)
	settle.Amount, settle.Valid = money.ToMinor(centsToYuan(req.Amount)), &none
	settle.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.Amount, row.GameKey, row.GameID = "credit", req.Amount, "", req.GameId
		row.Balance, row.BalanceNew = 0, cents(res.After.Yuan)
	}
	return sc.Callback.Then(ctx, e, settle, callback.Keep)
}

// Revoke takes back a play or credit KA never got an answer for. The wallet's order-level rollback gives back the bet that
// went with the same order key; win is what to take back (0 for free-game rounds and credits).
func Revoke(ctx context.Context, sc *svc.ServiceContext, req *types.KaRevokeReq) (callback.Result, error) {
	var transID string
	if req.RevokedAction == "credit" {
		transID = fmt.Sprintf("%s_credit%d", req.TransactionId, req.Round)
	} else {
		transID = fmt.Sprintf("%s_%d", req.TransactionId, req.Round)
	}
	order, _ := sc.Flow.Orders().ByTransID(ctx, req.PartnerPlayerId, transID)
	if order == nil {
		return callback.Result{}, errNotFound
	}
	// a retried revoke replays its answer instead of taking the money back a second time
	e := callback.Event{
		Vendor: vka.Code, Account: req.PartnerPlayerId, Key: transID + "_revoke", OrderKey: transID, RoundID: order.RoundID, GameKey: req.GameId,
		Currency: req.Currency, Amount: money.ToMinor(centsToYuan(req.Win)), Request: req, FastDuplicate: true,
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.Amount, row.GameKey, row.GameID = "revoke", req.Win-req.Bet, "", req.GameId
		row.Balance, row.BalanceNew = 0, cents(res.After.Yuan)
	}
	return sc.Callback.Rollback(ctx, e)
}
