// Package cosmoplay holds the logic behind Cosmoplay's wallet hooks: auth-check, bet-result, win-result and
// cancel-result.
//
// A spin (SpinID) is the order. Its calls are recorded in the player's order list as "bet:<SpinID>", "win:<SpinID>"
// and "cancel:<SpinID>"; a call that comes again is answered with the balance its first answer left. Amounts are
// integer cents on the wire.
package cosmoplay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vcp "oa.98ent.com/p9/game-connector/pkg/vendors/cosmoplay"

	"github.com/zeromicro/go-zero/core/logx"
)

type errRsp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func refuse(status, code int, msg string) any {
	return vendorhttp.Status{Code: status, Body: errRsp{Code: code, Message: msg}}
}

var (
	unauthorized = refuse(http.StatusUnauthorized, 16, "Unauthorized")
	badRequest   = refuse(http.StatusBadRequest, 3, "Bad Request")
	internal     = refuse(http.StatusInternalServerError, 13, "Internal Server Error")
)

// BadBody is what a request that cannot be read gets.
var BadBody any = badRequest

type authCheckRsp struct {
	GameID             string `json:"GameID"`
	IsWalletIntegrated bool   `json:"IsWalletIntegrated"`
	Balance            int64  `json:"Balance,omitempty"`
}

type resultRsp struct {
	Balance int64  `json:"Balance"`
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// cents is a balance in yuan as the integer cents Cosmoplay speaks.
func cents(yuan float64) int64 { return money.FloorMinor(yuan, 2) }

func centsOfMinor(minor int64) int64 { return cents(money.ToYuan(minor)) }

func yuanOfCents(c int64) float64 { return float64(c) / 100 }

type call struct {
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	cfg vcp.Config
}

func begin(ctx context.Context, sc *svc.ServiceContext) (*call, bool) {
	cfg, err := vendorcfg.Load[vcp.Config](ctx, sc.VendorCfg, vcp.Code)
	if err != nil || !cfg.VerifyBearer(vendorhttp.Header(ctx, "Authorization")) {
		return nil, false
	}
	return &call{sc: sc, f: sc.Flow, cfg: cfg}, true
}

// ---- auth-check -----------------------------------------------------------------------------------

func AuthCheck(ctx context.Context, sc *svc.ServiceContext, _ *types.CosmoplayReq) any {
	c, ok := begin(ctx, sc)
	if !ok {
		return unauthorized
	}
	var req struct{ AuthToken, PlayerID, GameID string }
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		return badRequest
	}
	sess, err := sc.CosmoplaySessions.Find(ctx, req.AuthToken)
	if err != nil || sess == nil || sess.PlayerID != req.PlayerID {
		logx.WithContext(ctx).Errorf("[cb|cosmoplay|u=%s] auth-check: no session for the token (%v)", req.PlayerID, err)
		return unauthorized
	}
	rsp := authCheckRsp{GameID: req.GameID}
	if b, err := c.f.BalanceOf(ctx, vcp.Code, vcp.AccountOf(sess.Username), sess.Currency); err == nil && b.Code == int32(wallet.Code_SUCCESS) {
		rsp.Balance = cents(b.Yuan)
	}
	return rsp
}

// ---- bet-result / win-result / cancel-result ------------------------------------------------------

type spin struct {
	SpinID    string `json:"SpinID"`
	RoundID   string `json:"RoundID"`
	PlayerID  string `json:"PlayerID"`
	GameID    string `json:"GameID"`
	BetAmount int64  `json:"BetAmount"`
	WinAmount int64  `json:"WinAmount"`
}

// Job is one money hook's request after the checks: the spin and the player's account.
type Job struct {
	s       spin
	account string
}

var (
	errUnauthorized = errors.New("cosmoplay: unauthorized")
	errBadRequest   = errors.New("cosmoplay: bad request")
	errFunds        = errors.New("cosmoplay: not enough balance")
	errBalance      = errors.New("cosmoplay: balance unreadable")
)

// Wallet is Cosmoplay's side of a money callback (handler/callback.Vendor): the bearer check, the body, the replies.
type Wallet struct{}

func (Wallet) Open(ctx context.Context, sc *svc.ServiceContext, _ *types.CosmoplayReq) (*Job, error) {
	if _, ok := begin(ctx, sc); !ok {
		return nil, errUnauthorized
	}
	var s spin
	if err := json.Unmarshal(vendorhttp.Body(ctx), &s); err != nil {
		return nil, errBadRequest
	}
	account, ok := vcp.PlayerAccount(s.PlayerID)
	if !ok {
		return nil, errBadRequest
	}
	return &Job{s: s, account: account}, nil
}

func (Wallet) Reply(_ context.Context, _ *Job, res callback.Result, err error) any {
	switch {
	case errors.Is(err, errUnauthorized):
		return unauthorized
	case errors.Is(err, errBadRequest):
		return badRequest
	case errors.Is(err, errFunds):
		return resultRsp{Balance: cents(res.Before.Yuan), Code: 17, Message: "Not Enough Balance"}
	case err != nil:
		return internal
	case res.Duplicate: // a call that comes again gets the balance its first answer left
		return resultRsp{Balance: centsOfMinor(res.Row.BalanceNew)}
	}
	return resultRsp{Balance: cents(res.After.Yuan)}
}

// event is what the three hooks have in common. Calls are recorded as "<prefix><SpinID>"; a failed wallet call
// leaves an audit-only row under the bare SpinID.
func event(j *Job, prefix, trans string) callback.Event {
	s := j.s
	return callback.Event{
		Vendor: vcp.Code, Account: j.account, Key: prefix + s.SpinID, FailKey: s.SpinID, OrderKey: s.SpinID, RoundID: s.RoundID, RoundNo: s.RoundID,
		GameKey: s.GameID, Currency: "USD", Request: s, ReadBalance: true, FailRow: true,
		Audit: func(row *orders.Info, res callback.Result) {
			row.TransType, row.GameKey, row.GameID, row.Currency, row.Balance = trans, "", s.GameID, "", res.Before.Minor
		},
	}
}

// betOf is the stake of the spin's bet in minor units, 0 when we have no record of it.
func betOf(ctx context.Context, sc *svc.ServiceContext, j *Job) int64 {
	if o, _ := sc.Flow.Orders().ByTransID(ctx, j.account, "bet:"+j.s.SpinID); o != nil {
		return o.Amount
	}
	return 0
}

func BetResult(ctx context.Context, sc *svc.ServiceContext, j *Job) (callback.Result, error) {
	e := event(j, "bet:", "bet")
	stake := yuanOfCents(j.s.BetAmount)
	e.Amount = money.ToMinor(stake)
	e.BeforeMoney = func(_ context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if bal.Code != int32(wallet.Code_SUCCESS) {
			return callback.Fill{}, errBalance
		}
		if bal.Yuan < stake {
			return callback.Fill{}, errFunds
		}
		return callback.Fill{}, nil
	}
	return sc.Callback.Bet(ctx, e)
}

func WinResult(ctx context.Context, sc *svc.ServiceContext, j *Job) (callback.Result, error) {
	e := event(j, "win:", "win")
	e.BalanceOptional = true
	e.Amount = money.ToMinor(yuanOfCents(j.s.WinAmount))
	return sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		stake := betOf(ctx, sc, j)
		e.Valid = &stake
		return tx.Settle(ctx, e)
	})
}

func CancelResult(ctx context.Context, sc *svc.ServiceContext, j *Job) (callback.Result, error) {
	e := event(j, "cancel:", "cancel")
	e.BalanceOptional = true
	return sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		e.Amount = betOf(ctx, sc, j)
		return tx.Cancel(ctx, e)
	})
}
