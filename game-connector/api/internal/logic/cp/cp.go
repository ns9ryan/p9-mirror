// Package cp holds the logic behind CP's wallet callbacks.
//
// CP posts {appid, time, token, message}; message is a JSON string with the real request. Answers are
// HTTP 200 {"code", "msg", "data"} on success and {"code", "message"} on failure.
package cp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vcp "oa.98ent.com/p9/game-connector/pkg/vendors/cp"

	"github.com/zeromicro/go-zero/core/logx"
)

// CP's failure codes.
const (
	codeBadRequest   = 1110
	codeNoPlayer     = 1116
	codeInsufficient = 1117
	codeNoOrder      = 1118
	codeDuplicate    = 1119
	codeUnknown      = 1199
)

func fail(code int, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

// Bodies for an unreadable request. /get really answers with the key "account" (a legacy typo).
var (
	BadBalanceBody = map[string]any{"account": codeBadRequest, "message": "Parameter error"}
	BadBody        = fail(codeBadRequest, "Parameter error")
)

func okBody(yuan float64, withTime bool) types.CpResp {
	d := types.CpRespData{Balance: yuan, Currency: vcp.Currency}
	if withTime {
		d.UpdatedMs = time.Now().UnixMilli()
	}
	return types.CpResp{Code: 0, Msg: "success", Data: d}
}

// message is the decoded "message" string.
type message[T any] struct {
	GameKey string `json:"game_key"`
	SubUID  string `json:"sub_uid"`
	GameID  string `json:"game_id"`
	BetID   string `json:"bet_id"`
	Extra   string `json:"extra"`
	BetInfo T      `json:"bet_info"`
}

type betInOut struct {
	BetID         string  `json:"bet_id"`
	BetAmount     float64 `json:"bet_amount"`
	WinAmount     float64 `json:"win_amount"`
	RoundID       string  `json:"round_id"`
	TransactionID string  `json:"transaction_id"`
}

type betOut struct {
	BetID         string  `json:"bet_id"`
	BetAmount     float64 `json:"bet_amount"`
	RoundID       string  `json:"round_id"`
	TransactionID string  `json:"transaction_id"`
}

type betCancel struct {
	BetID     string  `json:"bet_id"`
	BetAmount float64 `json:"bet_amount"`
	RoundID   string  `json:"round_id"`
}

func BalanceGet(ctx context.Context, sc *svc.ServiceContext, req *types.CpRequest) any {
	var m message[struct{}]
	if json.Unmarshal([]byte(req.Message), &m) != nil {
		return vendorhttp.Status{Code: 400, Body: map[string]string{"error": "invalid message"}}
	}
	bal, err := sc.Flow.BalanceOf(ctx, vcp.Code, m.SubUID, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|cp|u=%s] balance failed: %v", m.SubUID, err)
		return fail(codeNoPlayer, "Player does not exist")
	}
	return okBody(bal.Yuan, false) // not floored: CP gets the exact balance
}

// Call is one decoded money callback.
type Call[T any] struct {
	message[T]
	req *types.CpRequest
}

// Wallet is CP's side of a money callback (handler/callback.Vendor): the inner message and the replies.
type Wallet[T any] struct{}

// One per bet_info shape, for the handlers.
var (
	InOut  Wallet[betInOut]
	Out    Wallet[betOut]
	Cancel Wallet[betCancel]
)

var (
	errBadMessage = errors.New("cp: invalid message")
	errUnknown    = errors.New("cp: unknown error")
	errNoOrder    = errors.New("cp: order does not exist")
	errCancelled  = errors.New("cp: already cancelled")
	errFunds      = errors.New("cp: stake above the balance")
)

func (Wallet[T]) Open(_ context.Context, _ *svc.ServiceContext, req *types.CpRequest) (*Call[T], error) {
	d := &Call[T]{req: req}
	if json.Unmarshal([]byte(req.Message), &d.message) != nil {
		return nil, errBadMessage
	}
	return d, nil
}

func (Wallet[T]) Reply(_ context.Context, _ *Call[T], res callback.Result, err error) any {
	switch {
	case errors.Is(err, errBadMessage): // HTTP 400, what CP saw before
		return vendorhttp.Status{Code: 400, Body: map[string]string{"error": "invalid message"}}
	case errors.Is(err, callback.ErrNoPlayer):
		return fail(codeNoPlayer, "Player does not exist")
	case errors.Is(err, callback.ErrInsufficient):
		return fail(codeInsufficient, "Player balance is insufficient")
	case errors.Is(err, errNoOrder):
		return fail(codeNoOrder, "Order does not exist")
	case errors.Is(err, errFunds):
		return fail(codeNoOrder, "Insufficient funds")
	case errors.Is(err, errCancelled), err == nil && res.Duplicate:
		return fail(codeDuplicate, "Duplicate Order")
	case err != nil:
		return fail(codeUnknown, "Unknown error generic error return")
	}
	return res.Body
}

// event is what every CP money call has in common: the balance is read under the lock, before the duplicate check.
func event(sub, key, betID, round, game string, yuan float64, req *types.CpRequest) callback.Event {
	return callback.Event{
		Vendor: vcp.Code, Account: sub, Key: key, OrderKey: betID, RoundID: round, RoundNo: round, GameKey: game,
		Currency: vcp.Currency, Amount: money.ToMinor(yuan), Request: req, BalanceFirst: true,
		Response: func(res callback.Result) any { return okBody(res.After.Yuan, true) },
	}
}

// settlement pays winAmount; its row carries the stake, which is also confirmed as the valid bet.
func settlement(d *Call[betInOut]) callback.Event {
	b := d.BetInfo
	e := event(d.SubUID, b.TransactionID, b.BetID, b.RoundID, d.GameID, b.WinAmount, d.req)
	stake := money.ToMinor(b.BetAmount)
	e.Valid = &stake
	e.Audit = func(row *orders.Info, _ callback.Result) { row.Amount = stake }
	return e
}

func stake(sub, transID, betID, round, game string, yuan float64, req *types.CpRequest) callback.Event {
	e := event(sub, transID, betID, round, game, yuan, req)
	e.CheckFunds = true
	return e
}

// notInsufficient: CP's "insufficient" is for bets only.
func notInsufficient(res callback.Result, err error) (callback.Result, error) {
	if errors.Is(err, callback.ErrInsufficient) {
		err = errUnknown
	}
	return res, err
}

// TransferInOut places a bet and settles it in one call.
func TransferInOut(ctx context.Context, sc *svc.ServiceContext, d *Call[betInOut]) (callback.Result, error) {
	b := d.BetInfo
	bet := stake(d.SubUID, b.TransactionID, b.BetID, b.RoundID, d.GameID, b.BetAmount, d.req)
	return sc.Callback.Then(ctx, bet, settlement(d), callback.Keep)
}

// TransferOut places a bet.
func TransferOut(ctx context.Context, sc *svc.ServiceContext, d *Call[betOut]) (callback.Result, error) {
	b := d.BetInfo
	return sc.Callback.Bet(ctx, stake(d.SubUID, b.TransactionID, b.BetID, b.RoundID, d.GameID, b.BetAmount, d.req))
}

// TransferIn pays out a bet placed earlier.
func TransferIn(ctx context.Context, sc *svc.ServiceContext, d *Call[betInOut]) (callback.Result, error) {
	return notInsufficient(sc.Callback.Settle(ctx, settlement(d)))
}

// CancelOut cancels a bet and returns the stake. The bet must be on record and not already cancelled.
func CancelOut(ctx context.Context, sc *svc.ServiceContext, d *Call[betCancel]) (callback.Result, error) {
	b := d.BetInfo
	e := event(d.SubUID, "", b.BetID, b.RoundID, d.GameID, b.BetAmount, d.req) // no transaction id: no duplicate check by it
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		last, _ := sc.Flow.Orders().LastByOrderID(ctx, d.SubUID, b.BetID)
		switch {
		case last == nil:
			return callback.Fill{}, errNoOrder
		case last.Status == orders.StatusCancelled:
			return callback.Fill{}, errCancelled
		case b.BetAmount > bal.Yuan: // legacy rule, kept
			return callback.Fill{}, errFunds
		}
		return callback.Fill{}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) { row.TransId, row.Balance = b.BetID, res.After.Minor }
	return notInsufficient(sc.Callback.Cancel(ctx, e))
}
