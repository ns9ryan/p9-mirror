// Package tfgaming holds the logic behind TFGaming's wallet callbacks.
//
// A ticket is the order named by its ticketNum. A bet takes the stake; a settlement ("<ticketNum>_<time>") pays
// the ticket out, or with description "Unsettlement" takes a payout back; /rollback cancels a bet whose answer
// timed out. The order list keeps one record per call under its ticketNum ("<ticketNum>_rollback" for a rollback), and a
// call that comes again is answered with success and moves nothing. Success is HTTP 200 with an empty object.
package tfgaming

import (
	"context"
	"encoding/json"
	"errors"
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
	vtf "oa.98ent.com/p9/game-connector/pkg/vendors/tfgaming"

	"github.com/zeromicro/go-zero/core/logx"
)

type msg struct {
	Message string `json:"message,omitempty"`
}

func refuse(code int, m string) any { return vendorhttp.Status{Code: code, Body: msg{Message: m}} }

var (
	okBody       any = map[string]any{}
	unauthorized     = refuse(http.StatusUnauthorized, "unauthorized")
	invalid          = refuse(http.StatusBadRequest, "invalid request")
)

// BadBody is what a request that cannot be read gets.
var BadBody any = invalid

type ticketDetail struct {
	Currency string `json:"currency"`
}

type transferReq struct {
	LoginName    string        `json:"loginName"`
	Amount       float64       `json:"amount"`
	PlaceBet     bool          `json:"placeBet"`
	TicketNum    string        `json:"ticketNum"`
	Description  string        `json:"description"`
	TicketDetail *ticketDetail `json:"ticketDetail,omitempty"`
}

func (r transferReq) currency() string {
	if r.TicketDetail == nil {
		return ""
	}
	return r.TicketDetail.Currency
}

func orUSD(c string) string {
	if c == "" {
		return "USD"
	}
	return c
}

// Balance answers GET /wallet?loginName=.
func Balance(ctx context.Context, sc *svc.ServiceContext, _ *types.TfgamingBalanceReq) any {
	cfg, err := vendorcfg.Load[vtf.Config](ctx, sc.VendorCfg, vtf.Code)
	if err != nil || !vtf.Authorized(vendorhttp.Header(ctx, "Authorization"), cfg.PrivateToken) {
		return unauthorized
	}
	user := vendorhttp.Query(ctx, "loginName")
	if user == "" {
		return invalid
	}
	b, err := sc.Flow.BalanceOf(ctx, vtf.Code, user, "USD")
	if err != nil || b.Code != int32(wallet.Code_SUCCESS) {
		logx.WithContext(ctx).Errorf("[cb|tfgaming|u=%s] balance failed: %v", user, err)
		return refuse(http.StatusBadRequest, "member not found")
	}
	return map[string]float64{"balance": b.Yuan}
}

var (
	errDenied  = errors.New("tfgaming: unauthorized")
	errInvalid = errors.New("tfgaming: invalid request")
	errMember  = errors.New("tfgaming: member not found")
	errFunds   = errors.New("tfgaming: insufficient balance")
)

// Wallet is TFGaming's side of a money callback (handler/callback.Vendor): the token check, the body, the replies.
// Rollback is set for /rollback, whose failure message differs.
type Wallet struct{ Rollback bool }

func (Wallet) Open(ctx context.Context, sc *svc.ServiceContext, _ *types.TfgamingReq) (*transferReq, error) {
	cfg, err := vendorcfg.Load[vtf.Config](ctx, sc.VendorCfg, vtf.Code)
	if err != nil || !vtf.Authorized(vendorhttp.Header(ctx, "Authorization"), cfg.PrivateToken) {
		return nil, errDenied
	}
	var req transferReq
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil || req.LoginName == "" || req.TicketNum == "" {
		logx.WithContext(ctx).Errorf("[cb|tfgaming] bad body: %v", err)
		return nil, errInvalid
	}
	return &req, nil
}

func (w Wallet) Reply(_ context.Context, req *transferReq, _ callback.Result, err error) any {
	switch {
	case errors.Is(err, errDenied):
		return unauthorized
	case errors.Is(err, errInvalid):
		return invalid
	case errors.Is(err, errMember), errors.Is(err, callback.ErrNoPlayer):
		return refuse(http.StatusBadRequest, "member not found")
	case errors.Is(err, errFunds):
		return refuse(http.StatusBadRequest, "insufficient balance")
	case errors.Is(err, callback.ErrLock):
		return refuse(http.StatusInternalServerError, "lock timeout")
	case err != nil:
		switch {
		case w.Rollback:
			return refuse(http.StatusBadRequest, "rollback failed")
		case req.PlaceBet:
			return refuse(http.StatusBadRequest, "bet failed")
		case strings.EqualFold(req.Description, "Unsettlement"):
			return refuse(http.StatusBadRequest, "unsettlement failed")
		}
		return refuse(http.StatusBadRequest, "settle failed")
	}
	return okBody // also for a call that comes again: success, nothing moved
}

// event is what the calls have in common. TFGaming's calls are told apart by their ticketNum.
func event(r *transferReq, key, order string) callback.Event {
	return callback.Event{
		Vendor: vtf.Code, Account: r.LoginName, Key: key, OrderKey: order, RoundID: order, RoundNo: order,
		GameKey: vtf.GameKey, Currency: r.currency(), Request: r,
	}
}

// Transfer is a bet, or a settlement.
func Transfer(ctx context.Context, sc *svc.ServiceContext, r *transferReq) (callback.Result, error) {
	if r.PlaceBet {
		return bet(ctx, sc, r)
	}
	return settle(ctx, sc, r)
}

// bet takes the stake. The amount is negative on the wire.
func bet(ctx context.Context, sc *svc.ServiceContext, r *transferReq) (callback.Result, error) {
	stake := -r.Amount
	e := event(r, r.TicketNum, r.TicketNum)
	e.Amount = money.ToMinor(stake)
	var before walletflow.Balance
	e.BeforeMoney = func(ctx context.Context, e callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		b, err := sc.Flow.BalanceOf(ctx, vtf.Code, r.LoginName, orUSD(e.Currency))
		if err != nil || b.Code != int32(wallet.Code_SUCCESS) {
			logx.WithContext(ctx).Errorf("[cb|tfgaming|u=%s|k=%s] balance failed: %v", r.LoginName, r.TicketNum, err)
			return callback.Fill{}, errMember
		}
		if b.Yuan < stake {
			return callback.Fill{}, errFunds
		}
		before = *b
		return callback.Fill{}, nil
	}
	e.Audit = func(row *orders.Info, _ callback.Result) { row.Balance = before.Minor }
	return sc.Callback.Bet(ctx, e)
}

// settle pays a ticket out (a loss is a payout of 0), or with description "Unsettlement" takes a payout back. The
// settlement's ticketNum is "<ticketNum>_<time>": the order is the bet's.
func settle(ctx context.Context, sc *svc.ServiceContext, r *transferReq) (callback.Result, error) {
	orig := r.TicketNum
	if i := strings.Index(orig, "_"); i > 0 {
		orig = orig[:i]
	}
	e := event(r, r.TicketNum, orig)
	return sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		var stake int64
		lastInt := ""
		if bet, _ := sc.Flow.Orders().ByTransID(ctx, r.LoginName, orig); bet != nil {
			stake, lastInt = bet.Amount, bet.IntTransId
			if e.Currency == "" {
				e.Currency = bet.Currency
			}
		}
		before, err := sc.Flow.BalanceOf(ctx, vtf.Code, r.LoginName, orUSD(e.Currency))
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|tfgaming|u=%s|k=%s] balance failed: %v", r.LoginName, r.TicketNum, err)
			return callback.Result{}, errMember
		}
		e.Audit = func(row *orders.Info, _ callback.Result) { row.Balance, row.LastIntTransId = before.Minor, lastInt }
		if strings.EqualFold(r.Description, "Unsettlement") {
			e.Amount = money.ToMinor(-r.Amount)
			e.Audit = func(row *orders.Info, _ callback.Result) {
				row.TransType, row.Amount, row.Balance, row.LastIntTransId = "unsettle", money.ToMinor(r.Amount), before.Minor, lastInt
			}
			return tx.Rollback(ctx, e)
		}
		e.Amount, e.Valid = money.ToMinor(r.Amount), &stake
		return tx.Settle(ctx, e)
	})
}

// Rollback cancels a bet whose answer TFGaming never got. When the bet never reached us there is nothing to undo.
func Rollback(ctx context.Context, sc *svc.ServiceContext, r *transferReq) (callback.Result, error) {
	e := event(r, r.TicketNum+"_rollback", r.TicketNum)
	e.BetKey, e.NoBet = r.TicketNum, callback.NoBetAck
	e.Amount = money.ToMinor(-r.Amount)
	e.BeforeMoney = func(ctx context.Context, e callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		if e.Currency == "" { // the bet's currency
			if bet, _ := sc.Flow.Orders().ByTransID(ctx, r.LoginName, r.TicketNum); bet != nil {
				return callback.Fill{Currency: bet.Currency}, nil
			}
		}
		return callback.Fill{}, nil
	}
	e.Audit = func(row *orders.Info, res callback.Result) { row.TransType, row.Balance = "rollback", res.After.Minor }
	return sc.Callback.Cancel(ctx, e)
}

// TokenValidate answers POST /token/validate: whose member token is this.
func TokenValidate(ctx context.Context, sc *svc.ServiceContext, _ *types.TfgamingReq) any {
	bad := vendorhttp.Status{Code: http.StatusBadRequest, Body: map[string]any{}}
	cfg, err := vendorcfg.Load[vtf.Config](ctx, sc.VendorCfg, vtf.Code)
	if err != nil || !vtf.Authorized(vendorhttp.Header(ctx, "Authorization"), cfg.CallbackAuthToken) {
		return bad
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil || req.Token == "" {
		return bad
	}
	user, err := sc.TFGSessions.Find(ctx, req.Token)
	if err != nil || user == "" {
		logx.WithContext(ctx).Infof("[cb|tfgaming] token validate: no session (%v)", err)
		return bad
	}
	return map[string]string{"loginName": user}
}
