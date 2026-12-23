// Package heibao holds the logic behind Heibao's settlement callback.
//
// One endpoint takes a signed envelope whose data is a settlement of one round (gn). The round's first callback
// (bi 0) takes the stake and, unless it is a pre-consume (t 1), settles it at once; a later one (bi > 0) settles the
// stake taken before; ca 1 cancels the round. Each callback is the order "<gn>_<bi>". Every answer is HTTP 200 with
// a signed {rd, t, sign, code[, data]}.
package heibao

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vhb "oa.98ent.com/p9/game-connector/pkg/vendors/heibao"

	"github.com/zeromicro/go-zero/core/logx"
)

// Heibao answer codes.
const (
	codeOK           = 0
	codeInsufficient = 10
	codeFail         = 10001
)

// settlement is the content of the envelope's data. Amounts are in 0.0001 units.
type settlement struct {
	UN string `json:"un"` // the player's login name
	GN int64  `json:"gn"` // round id
	K  string `json:"k"`  // game key
	CY string `json:"cy"` // currency
	C  int64  `json:"c"`  // cost
	W  int64  `json:"w"`  // win
	BT int64  `json:"bt"` // bet time, ms
	BI int    `json:"bi"` // batch index: 0 the first or only, 1+ the final
	T  int    `json:"t"`  // 1 pre-consume, 100 done
	CA int    `json:"ca"` // 1 cancel
}

type resp struct {
	RD   string `json:"rd"`
	T    string `json:"t"`
	Sign string `json:"sign"`
	Code int    `json:"code"`
	Data string `json:"data,omitempty"`
}

// reply signs an answer. balance is in 0.0001 units; with no currency there is no data.
func reply(code int, balance int64, ccy, secret string) resp {
	rd, t := strconv.Itoa(rand.Intn(100000)), strconv.FormatInt(time.Now().UnixMilli(), 10)
	params := map[string]string{"code": strconv.Itoa(code), "rd": rd, "t": t}
	data := ""
	if ccy != "" {
		data = fmt.Sprintf(`{"co":%d,"cy":"%s"}`, balance, ccy)
		params["data"] = data
	}
	return resp{RD: rd, T: t, Sign: vhb.BuildSign(params, secret), Code: code, Data: data}
}

// BadBody is what a request that cannot be read gets (unsigned: there is no secret to sign with yet).
var BadBody = resp{Code: codeFail}

func Transfer(ctx context.Context, sc *svc.ServiceContext, req *types.HeibaoReq) any {
	cfg, err := vendorcfg.Load[vhb.Config](ctx, sc.VendorCfg, vhb.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|heibao] no config: %v", err)
		return BadBody
	}
	fail := func() any { return reply(codeFail, 0, "", cfg.Secret) }
	if !vhb.VerifySign(map[string]string{"operatorID": req.OperatorID, "rd": req.Rd, "t": req.T, "data": req.Data}, cfg.Secret, req.Sign) {
		logx.WithContext(ctx).Errorf("[cb|heibao] bad signature for operatorID=%s", req.OperatorID)
		return fail()
	}
	var d settlement
	if err := json.Unmarshal([]byte(req.Data), &d); err != nil {
		logx.WithContext(ctx).Errorf("[cb|heibao] bad data: %v", err)
		return fail()
	}
	h := handler{sc: sc, f: sc.Flow, cfg: cfg, d: d, req: req, round: strconv.FormatInt(d.GN, 10)}
	h.key = h.round + "_" + strconv.Itoa(d.BI)
	h.ccy = d.CY
	if h.ccy == "" {
		h.ccy = cfg.Currency
	}
	return h.locked(ctx)
}

type handler struct {
	sc    *svc.ServiceContext
	f     *walletflow.Flow
	cfg   vhb.Config
	d     settlement
	req   *types.HeibaoReq
	round string
	key   string // the callback's order: gn_bi
	ccy   string
}

func (h handler) tag() string { return "[cb|heibao|u=" + h.d.UN + "|k=" + h.key + "]" }

func (h handler) answer(code int, minor int64) any { return reply(code, minor, h.ccy, h.cfg.Secret) }

func (h handler) failed(ctx context.Context, reason string) any {
	h.f.Orders().Failed(ctx, &orders.Info{IntTransId: h.sc.ID.String(), UserID: h.d.UN, RoundID: h.round, TransId: h.key}, h.req, reason)
	return h.answer(codeFail, 0)
}

func (h handler) save(ctx context.Context, o *orders.Info, before, after *walletflow.Balance, status int) {
	now := time.Now()
	o.TransId, o.OrderID, o.RoundID, o.UserID, o.Currency, o.GameKey = h.key, h.round, h.round, h.d.UN, h.ccy, h.d.K
	o.Balance, o.BalanceNew, o.Status, o.CreateTime, o.UpdateTime = before.Minor, after.Minor, status, now, now
	o.IntTransId, o.WalletLogId = h.sc.ID.String(), strconv.FormatInt(after.OrderID, 10)
	h.f.Orders().Save(ctx, o, h.req, nil, "")
}

func (h handler) locked(ctx context.Context) any {
	var out any
	err := h.f.WithUser(ctx, walletflow.ParseUsername(h.d.UN), func(ctx context.Context) error { out = h.run(ctx); return nil })
	if err != nil {
		logx.WithContext(ctx).Errorf("%s lock failed: %v", h.tag(), err)
		return h.answer(codeFail, 0)
	}
	return out
}

func (h handler) run(ctx context.Context) any {
	d, f := h.d, h.f
	if o, _ := f.Orders().ByTransID(ctx, d.UN, h.key); o != nil {
		return h.answer(codeOK, o.BalanceNew)
	}
	before, err := f.BalanceOf(ctx, "", d.UN, h.ccy)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s balance failed: %v", h.tag(), err)
		return h.answer(codeFail, 0)
	}
	cost, win := money.ToYuan(d.C), money.ToYuan(d.W) // 0.0001 units are minor units
	settle := walletflow.SettleIn{VenCode: vhb.WalletCode, Username: d.UN, GameKey: d.K, OrderKey: h.key, Currency: h.ccy, Payout: win}

	// Cancel the round: give back the stake of its last record.
	if d.CA == 1 {
		last, _ := f.Orders().LastByRoundID(ctx, d.UN, h.round)
		if last == nil {
			logx.WithContext(ctx).Infof("%s cancel for an unknown round", h.tag())
			return h.answer(codeOK, money.FloorMinor(before.Yuan, 4))
		}
		after, err := f.Cancel(ctx, walletflow.CancelIn{VenCode: vhb.WalletCode, Username: d.UN, GameKey: d.K, OrderKey: h.key,
			Currency: h.ccy, Refund: money.ToYuan(last.Amount)})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s cancel failed: %v", h.tag(), err)
			return h.failed(ctx, "CancelOrder failed: "+err.Error())
		}
		h.save(ctx, &orders.Info{Amount: last.Amount, TransType: "cancel", LastIntTransId: last.IntTransId}, before, after, orders.StatusCancelled)
		return h.answer(codeOK, after.Minor)
	}

	// The final settlement of a round whose stake was taken by bi 0.
	if d.BI > 0 {
		prevKey := h.round + "_0"
		prev, _ := f.Orders().ByTransID(ctx, d.UN, prevKey)
		if prev == nil {
			logx.WithContext(ctx).Infof("%s bi=%d but bi=0 was never seen", h.tag(), d.BI)
			return h.answer(codeFail, 0)
		}
		// The wallet names the order by the stake's id; this callback has its own key, so give it the same id.
		if id := f.Orders().IntID(ctx, d.UN, prevKey); id > 0 {
			if err := f.Orders().SetIntID(ctx, d.UN, h.key, id); err != nil {
				logx.WithContext(ctx).Errorf("%s SetIntID failed: %v", h.tag(), err)
			}
		}
		after, err := f.Settle(ctx, settle)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s settle failed: %v", h.tag(), err)
			return h.failed(ctx, "SettleOrder failed: "+err.Error())
		}
		h.save(ctx, &orders.Info{Amount: money.ToMinor(win), TransType: "settle", LastIntTransId: prev.IntTransId}, before, after, orders.StatusSettled)
		return h.answer(codeOK, after.Minor)
	}

	// bi 0: take the stake.
	if before.Yuan < cost {
		logx.WithContext(ctx).Infof("%s insufficient balance %v < %v", h.tag(), before.Yuan, cost)
		return h.answer(codeInsufficient, money.FloorMinor(before.Yuan, 4))
	}
	bet, err := f.Bet(ctx, walletflow.BetIn{VenCode: vhb.WalletCode, Username: d.UN, GameKey: d.K, OrderKey: h.key, RoundNo: h.round,
		Currency: h.ccy, Amount: cost, At: time.UnixMilli(d.BT)})
	if err != nil {
		logx.WithContext(ctx).Errorf("%s bet failed: %v", h.tag(), err)
		return h.failed(ctx, "CreateOrder failed: "+err.Error())
	}
	if d.T == 1 { // pre-consume: the settlement comes later as bi 1
		h.save(ctx, &orders.Info{Amount: money.ToMinor(cost), TransType: "bet"}, before, bet, orders.StatusOpen)
		return h.answer(codeOK, bet.Minor)
	}
	after, err := f.Settle(ctx, settle)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s settle failed: %v", h.tag(), err)
		return h.failed(ctx, "SettleOrder failed: "+err.Error())
	}
	h.save(ctx, &orders.Info{Amount: money.ToMinor(cost), TransType: "settle"}, before, after, orders.StatusSettled)
	return h.answer(codeOK, after.Minor)
}
