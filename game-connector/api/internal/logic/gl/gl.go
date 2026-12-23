// Package gl holds the logic behind GL's wallet callbacks.
//
// GL calls one endpoint with a "method": accountBalance, betPlace, betReject, betWin, roundEnd. Every answer is
// HTTP 200 {"status":..}: "success" with the balance, or a GL error code ("INVALID_REFERENCE" for any failure,
// "INCOMPLETE_REQUEST" for an amount that does not read). A bet is the order reference_id+sub_id; the wallet
// order, the order list entry and the duplicate check all use that key.
package gl

import (
	"context"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vgl "oa.98ent.com/p9/game-connector/pkg/vendors/gl"

	"github.com/zeromicro/go-zero/core/logx"
)

// GL status codes (its documented error code table).
const (
	statusOK         = "success"
	statusIncomplete = "INCOMPLETE_REQUEST"
	statusInvalid    = "INVALID_REFERENCE"
)

type resp struct {
	Status    string `json:"status"`
	Username  string `json:"username,omitempty"`
	Balance   string `json:"balance,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

func now() string { return time.Now().Format("2006-01-02 15:04:05.000") }

func fail(status string) resp { return resp{Status: status, Timestamp: now()} }

// ok answers with the balance as a plain decimal ("100", "99.5"), not padded.
func ok(user string, yuan float64) resp {
	return resp{Status: statusOK, Username: user, Balance: strconv.FormatFloat(yuan, 'f', -1, 64), Timestamp: now()}
}

// BadBody is what a request that cannot be read gets.
var BadBody = fail(statusInvalid)

// Transfer checks the token and dispatches on method.
func Transfer(ctx context.Context, sc *svc.ServiceContext, req *types.GlReq) any {
	cfg, err := vendorcfg.Load[vgl.Config](ctx, sc.VendorCfg, vgl.Code)
	if err != nil || !cfg.TokenOK(req.Token) {
		logx.WithContext(ctx).Errorf("[cb|gl] refused: bad token or no config (%v)", err)
		return fail(statusInvalid)
	}
	h := handler{sc: sc, f: sc.Flow, req: req}
	switch req.Method {
	case "accountBalance":
		return h.balance(ctx)
	case "betPlace":
		return h.betPlace(ctx)
	case "betReject":
		return h.betReject(ctx)
	case "betWin":
		return h.betWin(ctx)
	case "roundEnd":
		// Nothing to book: the bets were settled one by one. GL only wants to know it arrived.
		return resp{Status: statusOK, Timestamp: now()}
	}
	logx.WithContext(ctx).Errorf("[cb|gl] unknown method %q", req.Method)
	return fail(statusInvalid)
}

type handler struct {
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	req *types.GlReq
}

func (h handler) orderKey() string { return h.req.ReferenceId + h.req.SubId }

func (h handler) tag() string { return "[cb|gl|u=" + h.req.Username + "|k=" + h.orderKey() + "]" }

// amount reads the request's amount string as yuan.
func (h handler) amount() (float64, bool) {
	v, err := strconv.ParseFloat(h.req.Amount, 64)
	if err != nil {
		return 0, false
	}
	return money.ToYuan(money.ToMinor(v)), true
}

// ---- accountBalance -------------------------------------------------------------------------------

func (h handler) balance(ctx context.Context) any {
	b, err := h.f.BalanceOf(ctx, vgl.Code, h.req.Username, vgl.FallbackCurrency)
	if err != nil || b.Code != int32(wallet.Code_SUCCESS) {
		logx.WithContext(ctx).Errorf("[cb|gl|u=%s] accountBalance failed: %v", h.req.Username, err)
		return fail(statusInvalid)
	}
	return ok(h.req.Username, b.Yuan)
}

// ---- betPlace / betReject / betWin ----------------------------------------------------------------

// reply answers a money call: every failure is INVALID_REFERENCE; a call that comes again gets the balance its
// first answer left.
func (h handler) reply(res callback.Result, err error) any {
	switch {
	case err != nil:
		return fail(statusInvalid)
	case res.Duplicate:
		return ok(h.req.Username, money.ToYuan(res.Row.BalanceNew))
	}
	return ok(h.req.Username, res.After.Yuan)
}

// event is what the three calls have in common: the bet's key is the order, the order-list entry and the
// duplicate check.
func (h handler) event(amount int64) callback.Event {
	r, key := h.req, h.orderKey()
	return callback.Event{
		Vendor: vgl.Code, Account: r.Username, Key: key, OrderKey: key, RoundID: r.Data.RoundReference, RoundNo: r.Data.RoundReference,
		Currency: vgl.FallbackCurrency, Amount: amount, Request: r, FailRow: true,
	}
}

// betPlace opens the bet's order. GL names the game by its display name, so the key is looked up first.
func (h handler) betPlace(ctx context.Context) any {
	r := h.req
	stake, good := h.amount()
	if !good {
		return fail(statusIncomplete)
	}
	e := h.event(money.ToMinor(stake))
	e.BeforeMoney = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
		gameKey, err := h.sc.Catalog.KeyOfGameName(ctx, strings.TrimSpace(r.Data.RoundGame), vgl.Code)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s betPlace: game %q not found: %v", h.tag(), r.Data.RoundGame, err)
		}
		return callback.Fill{GameKey: gameKey}, err
	}
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.GameID, row.ShoeID, row.Balance, row.Currency = r.Data.RoundGame, r.Data.RoundGame+r.SubId, res.After.Minor+e.Amount, res.After.Currency
	}
	return h.reply(h.sc.Callback.Bet(ctx, e))
}

// betReject cancels the bet and gives the stake back.
func (h handler) betReject(ctx context.Context) any {
	refund, good := h.amount()
	if !good {
		return fail(statusIncomplete)
	}
	e := h.event(money.ToMinor(refund))
	e.RoundID, e.RoundNo, e.BetKey = "", "", h.orderKey() // the bet's own game and round
	e.IsDuplicate = func(o *orders.Info) bool { return o.Status == orders.StatusCancelled }
	none := int64(0) // GL has no settlement report to confirm valid turnover later: none for a rejected bet
	e.Valid = &none
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.Amount, row.Currency, row.Balance = "reject", res.Bet.Amount, res.After.Currency, res.After.Minor
	}
	return h.reply(h.sc.Callback.Cancel(ctx, e))
}

// betWin pays the bet out (amount is the whole payout) and settles it.
func (h handler) betWin(ctx context.Context) any {
	payout, good := h.amount()
	if !good {
		return fail(statusIncomplete)
	}
	e := h.event(money.ToMinor(payout))
	e.RoundID, e.RoundNo, e.BetKey = "", "", h.orderKey()
	e.IsDuplicate = func(o *orders.Info) bool { return o.Status == orders.StatusSettled }
	e.Audit = func(row *orders.Info, res callback.Result) {
		row.TransType, row.Currency, row.Balance = "win", res.After.Currency, res.After.Minor
	}
	return h.reply(h.sc.Callback.Run(ctx, e, func(ctx context.Context, tx *callback.Tx) (callback.Result, error) {
		bet, _ := h.f.Orders().ByTransID(ctx, h.req.Username, e.Key)
		if bet == nil {
			logx.WithContext(ctx).Errorf("%s betWin: no such bet", h.tag())
			return callback.Result{}, callback.ErrNoBet
		}
		stake := bet.Amount // GL sends no valid-bet figure, so the whole stake counts
		e.Valid = &stake
		return tx.Settle(ctx, e)
	}))
}
