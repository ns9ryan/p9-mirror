// Package cfa88 holds the logic behind CFA88's wallet callbacks: GET /balance and POST /transfer.
//
// A transfer is one ticket event, identified by its Id; the ticket's Sid names the wallet order. The order list keeps
// one record per transfer under its Id, and a transfer that comes again gets the balance that first answer left.
package cfa88

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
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
	"oa.98ent.com/p9/game-connector/pkg/util/timeutil"
	vcf "oa.98ent.com/p9/game-connector/pkg/vendors/cfa88"

	"github.com/zeromicro/go-zero/core/logx"
)

type balanceRes struct {
	Balance string `json:"balance"`
}

func yuan(v float64) balanceRes { return balanceRes{Balance: strconv.FormatFloat(v, 'f', -1, 64)} }

var (
	unauthorized = vendorhttp.Status{Code: http.StatusUnauthorized}
	badRequest   = vendorhttp.Status{Code: http.StatusBadRequest, Body: map[string]any{}}
	serverError  = vendorhttp.Status{Code: http.StatusInternalServerError, Body: map[string]any{}}
)

// BadBody is what a request that cannot be read gets.
var BadBody any = badRequest

type ticket struct {
	BetAmount     string `json:"Bet_amount"`
	CreatedAt     string `json:"Created_date_time"`
	FightNumber   int    `json:"Fight_number"`
	MemberRefID   string `json:"Member_ref_id"`
	Sid           string `json:"Sid"`
	WinLossAmount string `json:"Win_loss_amount"`
}

type transferReq struct {
	Amount      string `json:"Amount"`
	Id          string `json:"Id"`
	MemberRefID string `json:"Member_ref_id"`
	Ticket      ticket `json:"Ticket"`
	Type        int    `json:"Type"`
}

func num(s string) float64 {
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

// Balance answers GET /balance?member_ref_id=<account>.
func Balance(ctx context.Context, sc *svc.ServiceContext, _ *types.Cfa88BalanceReq) any {
	cfg, err := vendorcfg.Load[vcf.Config](ctx, sc.VendorCfg, vcf.Code)
	if err != nil || !cfg.TokenOK(vendorhttp.Header(ctx, "Authorization")) {
		return unauthorized
	}
	user := vendorhttp.Query(ctx, "member_ref_id")
	b, err := sc.Flow.BalanceOf(ctx, vcf.Code, user, "USD")
	if err != nil || b.Code != int32(wallet.Code_SUCCESS) {
		logx.WithContext(ctx).Errorf("[cb|cfa88|u=%s] balance failed: %v", user, err)
		return map[string]any{"code": 210, "message": "USER_NOT_EXISTS"}
	}
	return yuan(b.Yuan)
}

var (
	errBad    = errors.New("cfa88: bad request")
	errServer = errors.New("cfa88: server error")
	errDenied = errors.New("cfa88: unauthorized")
)

// Wallet is CFA88's side of a money callback (handler/callback.Vendor): the token check, the body, the replies.
type Wallet struct{}

func (Wallet) Open(ctx context.Context, sc *svc.ServiceContext, _ *types.Cfa88TransferReq) (*transferReq, error) {
	cfg, err := vendorcfg.Load[vcf.Config](ctx, sc.VendorCfg, vcf.Code)
	if err != nil || !cfg.TokenOK(vendorhttp.Header(ctx, "Authorization")) {
		return nil, errDenied
	}
	var req transferReq
	if err := json.Unmarshal(vendorhttp.Body(ctx), &req); err != nil {
		logx.WithContext(ctx).Errorf("[cb|cfa88] bad request: %v", err)
		return nil, errBad
	}
	return &req, nil
}

func (Wallet) Reply(_ context.Context, req *transferReq, res callback.Result, err error) any {
	switch {
	case errors.Is(err, errDenied):
		return unauthorized
	case errors.Is(err, errBad):
		return badRequest
	case errors.Is(err, callback.ErrNoPlayer):
		return map[string]any{"traceId": req.MemberRefID, "status": "SC_USER_NOT_EXISTS"}
	case err != nil:
		return serverError
	case res.Duplicate: // a transfer that comes again gets the balance its first answer left
		return yuan(money.ToYuan(res.Row.BalanceNew))
	}
	return yuan(money.ToYuan(res.After.Minor))
}

type job struct {
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	req *transferReq
}

func (h job) tag() string { return "[cb|cfa88|u=" + h.req.MemberRefID + "|k=" + h.req.Id + "]" }

// confirmValid records the valid turnover of a settled ticket. CFA88 sends none: slot, fishing and category 2 games count the whole
// stake (the legacy fallback). For other games the valid bet is queued for the sweeper, which confirms what CFA88's tickets report.
func (h job) confirmValid(ctx context.Context, stake float64) {
	t := h.req.Ticket
	if h.sc.Catalog != nil && stake > 0 {
		if cat, err := h.sc.Catalog.GameCat(ctx, vcf.GameKey, vcf.Code); err == nil && (cat == 2 || cat == 3 || cat == 10) {
			if err := h.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vcf.Code, Username: t.MemberRefID, GameKey: vcf.GameKey, OrderKey: t.Sid, Valid: stake, BetCap: stake}); err != nil {
				logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", h.tag(), err)
			}
			return
		}
	}
	if h.sc.CFA88Queues.Valid != nil {
		if err := h.sc.CFA88Queues.Valid.Enqueue(ctx, h.req.MemberRefID, t.Sid); err != nil {
			logx.WithContext(ctx).Infof("%s valid bet enqueue failed sid=%s: %v", h.tag(), t.Sid, err)
		}
	}
}

// open and closed keep the sweeper's queue of open tickets: a bet (and a rollback, which opens the ticket again) joins it, a
// settle or cancel leaves it.
func (h job) open(ctx context.Context) {
	if q := h.sc.CFA88Queues.Settle; q != nil {
		if err := q.Enqueue(ctx, h.req.MemberRefID, h.req.Ticket.Sid); err != nil {
			logx.WithContext(ctx).Infof("%s queueing the open ticket failed sid=%s: %v", h.tag(), h.req.Ticket.Sid, err)
		}
	}
}

func (h job) closed(ctx context.Context) {
	if q := h.sc.CFA88Queues.Settle; q != nil {
		if err := q.Dequeue(ctx, h.req.MemberRefID, h.req.Ticket.Sid); err != nil {
			logx.WithContext(ctx).Infof("%s taking the ticket out of the open queue failed sid=%s: %v", h.tag(), h.req.Ticket.Sid, err)
		}
	}
}

// rawReason is the wallet's own message: the flow wraps a refusal for insufficient funds.
func rawReason(err error) string {
	if u, ok := err.(interface{ Unwrap() []error }); ok && errors.Is(err, callback.ErrInsufficient) {
		if es := u.Unwrap(); len(es) == 2 {
			return es[1].Error()
		}
	}
	return err.Error()
}

// Transfer is one ticket event. Every type is recorded as a "bet" row under the transfer's Id.
func Transfer(ctx context.Context, sc *svc.ServiceContext, r *transferReq) (callback.Result, error) {
	h := job{sc: sc, f: sc.Flow, req: r}
	t := r.Ticket
	signed := num(r.Amount)
	at, atErr := timeutil.StringToMillis(t.CreatedAt)
	e := callback.Event{
		Vendor: vcf.Code, Account: r.MemberRefID, Key: r.Id, OrderKey: t.Sid, RoundID: t.Sid, RoundNo: strconv.Itoa(t.FightNumber),
		GameKey: vcf.GameKey, Currency: vcf.Currency, Amount: money.ToMinor(math.Abs(signed)), Request: r, BalanceFirst: true,
	}
	if atErr == nil {
		e.At = time.UnixMilli(at)
	}
	e.BeforeDuplicate = func(_ context.Context, _ callback.Event, bal walletflow.Balance) error {
		if bal.Code != int32(wallet.Code_SUCCESS) {
			return callback.ErrNoPlayer
		}
		return nil
	}
	known := func() bool { return r.Type >= 0 && r.Type <= 13 }
	precheck := func(ctx context.Context, _ callback.Event, bal walletflow.Balance) (callback.Fill, error) {
		if r.Type != 0 {
			if _, err := sc.Flow.Orders().LastByRoundID(ctx, t.MemberRefID, t.Sid); err != nil {
				logx.WithContext(ctx).Errorf("%s round lookup failed: %v", h.tag(), err)
				return callback.Fill{}, errBad
			}
		}
		if bal.Yuan+signed < 0 {
			logx.WithContext(ctx).Errorf("%s insufficient balance", h.tag())
			return callback.Fill{}, errBad
		}
		if atErr != nil {
			return callback.Fill{}, errServer
		}
		if !known() {
			logx.WithContext(ctx).Errorf("%s unsupported type %d", h.tag(), r.Type)
			return callback.Fill{}, errBad
		}
		return callback.Fill{}, nil
	}
	e.BeforeMoney = precheck
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.Status, row.Amount, row.Balance = "bet", orders.StatusOpen, money.ToMinor(signed), res.Before.Minor
	}
	settled := func(stake float64) func(context.Context, callback.Event, callback.Result) {
		return func(ctx context.Context, _ callback.Event, _ callback.Result) {
			h.confirmValid(ctx, stake)
			h.closed(ctx)
		}
	}
	var res callback.Result
	var err error
	switch r.Type {
	case 0: // bet
		e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) { h.open(ctx) }
		res, err = sc.Callback.Bet(ctx, e)
	case 1, 2, 3: // win, loss, draw
		e.AfterMoney = settled(num(t.BetAmount))
		res, err = sc.Callback.Settle(ctx, e)
	case 4, 5: // cancel, refund
		e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) { h.closed(ctx) }
		res, err = sc.Callback.Cancel(ctx, e)
	case 6, 11, 12: // rollback, unsettle, uncancel
		e.Category = 8
		e.AfterMoney = func(ctx context.Context, _ callback.Event, _ callback.Result) { h.open(ctx) }
		res, err = sc.Callback.Rollback(ctx, e)
	case 13: // jackpot: a bet and its settle, one row
		settle := e
		settle.BeforeMoney, settle.AfterMoney = nil, settled(num(t.BetAmount))
		e.Audit = nil
		res, err = sc.Callback.Then(ctx, e, settle, callback.Keep)
	default: // deposit, withdraw, void, adjustment (and an unknown type, refused by the checks): no money moves
		res, err = sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
			if _, err := precheck(ctx, e, tx.Before()); err != nil {
				return callback.Result{}, err
			}
			now := time.Now()
			row := &orders.Info{TransId: r.Id, OrderID: t.Sid, RoundID: t.Sid, UserID: r.MemberRefID, Currency: vcf.Currency, Amount: money.ToMinor(signed),
				TransType: "bet", GameKey: vcf.GameKey, Balance: tx.Before().Minor, Status: orders.StatusOpen, IntTransId: sc.ID.String(), CreateTime: now, UpdateTime: now}
			sc.Flow.Orders().Save(ctx, row, r, nil, "")
			return callback.Result{Row: row}, nil
		})
	}
	if err != nil && !errors.Is(err, errBad) && !errors.Is(err, errServer) && !errors.Is(err, callback.ErrNoPlayer) && !errors.Is(err, callback.ErrLock) {
		logx.WithContext(ctx).Errorf("%s type %d failed: %v", h.tag(), r.Type, err)
		sc.Flow.Orders().Failed(ctx, &orders.Info{IntTransId: sc.ID.String(), UserID: r.MemberRefID, RoundID: t.Sid, TransId: r.Id}, r, rawReason(err))
	}
	return res, err
}
