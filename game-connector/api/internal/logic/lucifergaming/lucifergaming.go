// Package lucifergaming holds the logic behind LuciferGaming's wallet callbacks (the OneAPI aggregator: balance, bet, bet_result, rollback,
// adjustment and batch_operation). It is a port of the legacy handlers, call for call, including their habit of accepting every call
// unsigned (the legacy signature check was commented out).
//
// Every answer is HTTP 200 JSON. A success is {"uuid","status":"SC_OK","data":{username,currency,balance,retransmission}}; a failure is
// {"Uuid","status":"SC_..."} (the capital U is the legacy one). A call is identified by its transactionId: the order list keeps one record
// per call under that id, and a call that comes again is answered with the current balance and retransmission true.
//
// A bet placed while its round already has an open bet is appended onto that order instead of opening a second one, so a round has one
// wallet order whatever the number of bets, and the settle covers the whole chain.
package lucifergaming

import (
	"context"
	"encoding/json"
	"errors"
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
	vlg "oa.98ent.com/p9/game-connector/pkg/vendors/lucifergaming"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	scOK            = "SC_OK"
	scInvalid       = "SC_INVALID_REQUEST"
	scNoUser        = "SC_USER_NOT_EXISTS"
	scWrongCurrency = "SC_WRONG_CURRENCY"
	scNoFunds       = "SC_INSUFFICIENT_FUNDS"
	scNoTransaction = "SC_TRANSACTION_NOT_EXISTS"
	scUnknown       = "SC_UNKNOWN_ERROR"
)

// BadBody is what a request that cannot be read gets.
func BadBody() any { return fail("", scInvalid) }

func fail(uuid, status string) map[string]any { return map[string]any{"Uuid": uuid, "status": status} }

// trunc is the legacy int64(amount * scale), which truncates.
func trunc(v float64) int64 { return int64(v * money.Scale) }

// body decodes the raw request body into req; false is the legacy "invalid request".
func body(ctx context.Context, req any) bool {
	return json.Unmarshal(vendorhttp.Body(ctx), req) == nil
}

func ok(uuid, username, ccy string, bal float64, retrans bool) ResWallet {
	return ResWallet{Uuid: uuid, Status: scOK, Data: ResWalletData{Username: username, Currency: ccy, Balance: bal, ReTransmission: retrans}}
}

func ords(sc *svc.ServiceContext) walletflow.Orders { return sc.Flow.Orders() }

// balance reads the player's balance for a sub-vendor; an error means no such player.
func balance(ctx context.Context, sc *svc.ServiceContext, username, venCode string) (float64, error) {
	b, err := sc.Flow.BalanceOf(ctx, venCode, username, "")
	if err != nil {
		return 0, err
	}
	return b.Yuan, nil
}

// locked runs fn under the player's wallet lock; a lock that cannot be had is an unknown error.
func locked(ctx context.Context, sc *svc.ServiceContext, uuid, username string, fn func(ctx context.Context) any) any {
	var out any
	if err := sc.Flow.WithUser(ctx, walletflow.ParseUsername(username), func(ctx context.Context) error { out = fn(ctx); return nil }); err != nil {
		return fail(uuid, scUnknown)
	}
	return out
}

func gameCat(sc *svc.ServiceContext) func(ctx context.Context, gameCode string) int64 {
	return func(ctx context.Context, gameCode string) int64 {
		if sc.Catalog == nil {
			return 0
		}
		cat, err := sc.Catalog.GameCat(ctx, gameCode, vlg.ParentVenCode)
		if err != nil {
			return 0
		}
		return cat
	}
}

func betTime(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// settle is SettleOrder: a wallet that refuses because the order is already settled is answered, as the legacy gateway did, with an
// empty balance, which the callers read as "settled before" (the multiple-win path).
func settle(ctx context.Context, sc *svc.ServiceContext, in walletflow.SettleIn) (*walletflow.Balance, error) {
	b, err := sc.Flow.Settle(ctx, in)
	if err != nil && errors.Is(err, wallet.ErrInvalidOrderStatus) {
		return &walletflow.Balance{}, nil
	}
	return b, err
}

// ---- appended rounds (ATSUPACHI) ------------------------------------------------------------------

// touchRound restarts ATSUPACHI's one hour loss-timeout countdown for the round; a no-op for every other sub-vendor.
func touchRound(ctx context.Context, sc *svc.ServiceContext, venCode, username, round string) {
	if venCode != "LG_ATSUPACHI" {
		return
	}
	if err := sc.LGState.TouchRound(ctx, username, round); err != nil {
		logx.WithContext(ctx).Infof("[cb|lucifergaming|u=%s|k=%s] ATSUPACHI round activity write failed: %v", username, round, err)
	}
}

// clearRoundIfClosed drops the round's timeout tracking once every open bet on it has settled through a real callback, so the timeout
// does not force-settle a round that is already resolved.
func clearRoundIfClosed(ctx context.Context, sc *svc.ServiceContext, venCode, username, round string) {
	if venCode != "LG_ATSUPACHI" {
		return
	}
	if open, _ := ords(sc).OpenBets(ctx, username, round); len(open) > 0 {
		return
	}
	if err := sc.LGState.RemoveRound(ctx, username, round); err != nil {
		logx.WithContext(ctx).Infof("[cb|lucifergaming|u=%s|k=%s] ATSUPACHI round removal failed: %v", username, round, err)
	}
}

func chainBetAmt(ctx context.Context, sc *svc.ServiceContext, username, round string, head *orders.Info) float64 {
	if head == nil {
		return 0
	}
	all, _ := ords(sc).List(ctx, username)
	var total int64
	for _, leg := range orders.Chain(all, round, head) {
		if leg != nil {
			total += leg.Amount
		}
	}
	return money.ToYuan(total)
}

func headIntTransID(o *orders.Info) string {
	if o == nil {
		return ""
	}
	return o.IntTransId
}

// roundSettledPayout is the cumulative payout already applied to the round: the balance change of every settle record booked for it.
func roundSettledPayout(ctx context.Context, sc *svc.ServiceContext, username, round string) float64 {
	all, _ := ords(sc).List(ctx, username)
	var total int64
	for _, o := range all {
		if o != nil && o.RoundID == round && o.TransType == "settle" {
			total += o.BalanceNew - o.Balance
		}
	}
	return money.ToYuan(total)
}

func confirmValid(ctx context.Context, sc *svc.ServiceContext, gameCode, providerCode, settleBetID, username string, effectiveTurnover, betAmt float64) {
	vlg.ConfirmValidBet(ctx, sc.Flow, gameCat(sc), gameCode, providerCode, settleBetID, username, effectiveTurnover, betAmt)
}

func (s saveCtx) dequeue(ctx context.Context, username, betNo string) {
	if err := s.sc.LGQueue.Dequeue(ctx, username, betNo); err != nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] taking the bet off the pending queue failed bet_id=%s: %v", username, betNo, betNo, err)
	}
}

type saveCtx struct{ sc *svc.ServiceContext }

// ---- balance --------------------------------------------------------------------------------------

func WalletBalance(ctx context.Context, sc *svc.ServiceContext, _ *types.LuciferReq) any {
	var req ReqWalletBalance
	if !body(ctx, &req) {
		return fail(req.Uuid, scInvalid)
	}
	// Balance has no providerCode, so it stays on the generic parent.
	bal, err := balance(ctx, sc, req.Username, vlg.ParentVenCode)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s] balance failed: %v", req.Username, err)
		return fail(req.Uuid, scNoUser)
	}
	return ok(req.Uuid, req.Username, req.Currency, bal, false)
}

// ---- bet ------------------------------------------------------------------------------------------

func WalletBet(ctx context.Context, sc *svc.ServiceContext, _ *types.LuciferReq) any {
	var req ReqWalletBet
	if !body(ctx, &req) {
		return fail(req.Uuid, scInvalid)
	}
	venCode := vlg.VenCodeOf(req.ProviderCode)
	bal, err := balance(ctx, sc, req.Username, venCode)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s] balance failed: %v", req.Username, err)
		return fail(req.Uuid, scNoUser)
	}
	if o, _ := ords(sc).ByTransID(ctx, req.Username, req.TransactionID); o != nil {
		return ok(req.Uuid, req.Username, req.Currency, bal, true)
	}
	if bal < req.Amount {
		return fail(req.Uuid, scNoFunds)
	}
	return locked(ctx, sc, req.Uuid, req.Username, func(ctx context.Context) any {
		// again under the lock
		if o, _ := ords(sc).ByTransID(ctx, req.Username, req.TransactionID); o != nil {
			return ok(req.Uuid, req.Username, req.Currency, bal, true)
		}
		// A bet placed while the round already has an open bet grows that order (the vendor's settles often carry a betId matching neither
		// bet of the round; a round with one open order is the only case the settle can tell apart).
		if open, _ := ords(sc).OpenBets(ctx, req.Username, req.RoundID); len(open) > 0 {
			return appendOnto(ctx, sc, req, venCode, bal, open[0])
		}
		nb, err := sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: venCode, Username: req.Username, GameKey: req.GameCode, OrderKey: req.BetID,
			RoundNo: req.RoundID, Currency: req.Currency, Amount: req.Amount, At: betTime(req.Timestamp)})
		if err != nil || nb == nil {
			logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] CreateOrder failed bet_id=%s: %v", req.Username, req.BetID, req.BetID, err)
			return fail(req.Uuid, scUnknown)
		}
		res := ok(req.Uuid, req.Username, req.Currency, nb.Yuan, false)
		ords(sc).Save(ctx, &orders.Info{
			TransId: req.TransactionID, OrderID: req.BetID, RoundID: req.RoundID, UserID: req.Username, Amount: trunc(req.Amount), Currency: req.Currency,
			TransType: "bet", GameKey: req.GameCode, Balance: trunc(bal), BalanceNew: nb.Minor, CreateTime: time.Now(), Status: 1,
			IntTransId: sc.ID.String(), WalletLogId: idStr(nb.OrderID),
		}, req, res, "")
		if err := sc.LGQueue.Enqueue(ctx, req.Username, req.BetID); err != nil {
			logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] queueing the bet failed bet_id=%s: %v", req.Username, req.BetID, req.BetID, err)
		}
		sc.LGState.SetExternalID(ctx, req.Username, req.BetID, req.ExternalTransactionID)
		touchRound(ctx, sc, venCode, req.Username, req.RoundID)
		return res
	})
}

// appendOnto grows the round's existing open order instead of opening a parallel one. Only the head bet is queued for the sweeper:
// settling the head closes the whole wallet order, appended legs included.
func appendOnto(ctx context.Context, sc *svc.ServiceContext, req ReqWalletBet, venCode string, oldBal float64, head *orders.Info) any {
	ap, err := sc.Flow.Append(ctx, walletflow.AppendIn{VenCode: venCode, Username: req.Username, GameKey: req.GameCode, OrderKey: head.OrderID,
		RoundNo: req.RoundID, Currency: req.Currency, Category: 1, Extra: req.Amount, At: betTime(req.Timestamp)})
	if err != nil || ap == nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] AppendBet failed onto order=%s: %v", req.Username, req.BetID, head.OrderID, err)
		return fail(req.Uuid, scUnknown)
	}
	res := ok(req.Uuid, req.Username, req.Currency, ap.Yuan, false)
	ords(sc).Save(ctx, &orders.Info{
		TransId: req.TransactionID, OrderID: req.BetID, // the leg's own id, distinct from the head's
		RoundID: req.RoundID, UserID: req.Username, Amount: trunc(req.Amount), Currency: req.Currency, TransType: "bet", GameKey: req.GameCode,
		Balance: trunc(oldBal), BalanceNew: ap.Minor, CreateTime: time.Now(), Status: 1, IntTransId: sc.ID.String(),
		LastIntTransId: head.IntTransId, WalletLogId: idStr(ap.OrderID),
	}, req, res, "")
	touchRound(ctx, sc, venCode, req.Username, req.RoundID)
	return res
}

// ---- bet_result -----------------------------------------------------------------------------------

func WalletBetResult(ctx context.Context, sc *svc.ServiceContext, _ *types.LuciferReq) any {
	var req ReqWalletBetResult
	if !body(ctx, &req) {
		return fail(req.Uuid, scInvalid)
	}
	venCode := vlg.VenCodeOf(req.ProviderCode)
	bal, err := balance(ctx, sc, req.Username, venCode)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s] balance failed: %v", req.Username, err)
		return fail(req.Uuid, scNoUser)
	}
	if o, _ := ords(sc).ByTransID(ctx, req.Username, req.TransactionID); o != nil {
		return ok(req.Uuid, req.Username, req.Currency, bal, true)
	}
	// Settling races a bet's append decision and the sweeper, both of which touch the round's chain: the same lock.
	return locked(ctx, sc, req.Uuid, req.Username, func(ctx context.Context) any {
		if o, _ := ords(sc).ByTransID(ctx, req.Username, req.TransactionID); o != nil {
			return ok(req.Uuid, req.Username, req.Currency, bal, true)
		}
		getOrder, oerr := ords(sc).LastByOrderID(ctx, req.Username, req.BetID)
		if oerr != nil && req.ResultType != "BET_WIN" && req.ResultType != "BET_LOSE" {
			return fail(req.Uuid, scNoTransaction)
		}
		settleBetID := req.BetID
		if getOrder == nil {
			if open, _ := ords(sc).OpenBets(ctx, req.Username, req.RoundID); len(open) > 0 {
				getOrder, settleBetID = open[0], open[0].OrderID
			}
		}
		betAmt := req.BetAmount
		if getOrder != nil {
			// A round that grew by appends has its stake spread across the chain; the vendor's BetAmount covers only the first bet.
			if chain := chainBetAmt(ctx, sc, req.Username, req.RoundID, getOrder); chain > betAmt {
				betAmt = chain
			}
		}

		record := func(amount float64, balAfter float64, minor int64, walletLog string, retrans bool) any {
			res := ok(req.Uuid, req.Username, req.Currency, balAfter, retrans)
			ords(sc).Save(ctx, &orders.Info{
				TransId: req.TransactionID, OrderID: settleBetID, UserID: req.Username, RoundID: req.RoundID, Amount: trunc(betAmt), Currency: req.Currency,
				TransType: "settle", GameKey: req.GameCode, Balance: trunc(bal), BalanceNew: minor, CreateTime: time.Now(), Status: 3,
				IntTransId: sc.ID.String(), LastIntTransId: headIntTransID(getOrder), // closes the append chain
				WalletLogId: walletLog,
			}, req, res, "")
			saveCtx{sc}.dequeue(ctx, req.Username, settleBetID)
			confirmValid(ctx, sc, req.GameCode, req.ProviderCode, settleBetID, req.Username, req.EffectiveTurnover, betAmt)
			clearRoundIfClosed(ctx, sc, venCode, req.Username, req.RoundID)
			return res
		}

		// END only closes the order: no payout, the balance does not change.
		if req.ResultType == "END" {
			resp, err := settle(ctx, sc, walletflow.SettleIn{VenCode: venCode, Username: req.Username, GameKey: req.GameCode, OrderKey: settleBetID, Currency: req.Currency, Payout: 0})
			if err != nil || resp == nil {
				logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] SettleOrder(END) failed: %v", req.Username, settleBetID, err)
				return fail(req.Uuid, scUnknown)
			}
			after := bal
			if resp.Minor != 0 {
				after = resp.Yuan
			}
			return record(0, after, trunc(after), idStr(resp.OrderID), true)
		}

		// BET_WIN and BET_LOSE come with no bet callback: the bet is created first.
		if (req.ResultType == "BET_WIN" || req.ResultType == "BET_LOSE") && getOrder == nil {
			if bal < req.BetAmount {
				return fail(req.Uuid, scNoFunds)
			}
			if _, err := sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: venCode, Username: req.Username, GameKey: req.GameCode, OrderKey: req.BetID,
				RoundNo: req.RoundID, Currency: req.Currency, Amount: req.BetAmount, At: betTime(req.BetTime)}); err != nil {
				return fail(req.Uuid, scUnknown)
			}
		}

		amount := req.JackpotAmount + req.WinAmount
		resp, err := settle(ctx, sc, walletflow.SettleIn{VenCode: venCode, Username: req.Username, GameKey: req.GameCode, OrderKey: settleBetID, Currency: req.Currency, Payout: amount})
		if err != nil || resp == nil {
			logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] SettleOrder failed bet_id=%s: %v", req.Username, settleBetID, req.BetID, err)
			return fail(req.Uuid, scUnknown)
		}
		after, minor, walletLog := bal, trunc(bal), idStr(resp.OrderID)
		if resp.Minor != 0 {
			after, minor = resp.Yuan, resp.Minor
		} else {
			// a second win on the same bet: a negative bet moves the money
			logx.WithContext(ctx).Infof("[cb|lucifergaming|u=%s|k=%s] multiple settle: game %s", req.Username, settleBetID, req.GameCode)
			co, err := sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: venCode, Username: req.Username, GameKey: req.GameCode, OrderKey: settleBetID,
				RoundNo: req.RoundID, Currency: req.Currency, Amount: -req.WinAmount, At: betTime(req.BetTime)})
			if err != nil {
				return fail(req.Uuid, scUnknown)
			}
			after, minor, walletLog = co.Yuan, co.Minor, idStr(co.OrderID)
		}
		return record(amount, after, minor, walletLog, false)
	})
}

// ---- rollback -------------------------------------------------------------------------------------

func WalletRollback(ctx context.Context, sc *svc.ServiceContext, _ *types.LuciferReq) any {
	var req ReqWalletRollback
	if !body(ctx, &req) {
		return fail(req.Uuid, scInvalid)
	}
	return locked(ctx, sc, req.Uuid, req.Username, func(ctx context.Context) any { return rollback(ctx, sc, req) })
}

func rollback(ctx context.Context, sc *svc.ServiceContext, req ReqWalletRollback) any {
	venCode := vlg.VenCodeOf(req.ProviderCode)
	bal, err := balance(ctx, sc, req.Username, venCode)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s] balance failed: %v", req.Username, err)
		return fail(req.Uuid, scNoUser)
	}
	if o, _ := ords(sc).ByTransID(ctx, req.Username, req.TransactionID); o != nil {
		return ok(req.Uuid, req.Username, req.Currency, bal, true)
	}
	order := rollbackTarget(ctx, sc, req)
	if order == nil {
		return fail(req.Uuid, scNoTransaction)
	}
	// A win is undone by taking its payout back (the recorded balance change), never by the request's amount.
	if paid := order.BalanceNew - order.Balance; order.TransType == "settle" && paid > 0 {
		return rollbackPayout(ctx, sc, req, venCode, bal, order, paid)
	}
	// A bet, or a lost round, gives the stake back. No funds check: this pays the player.
	rollbackAmount := money.ToYuan(order.Amount)
	resp, err := sc.Flow.Cancel(ctx, walletflow.CancelIn{VenCode: venCode, Username: req.Username, GameKey: req.GameCode, OrderKey: walletKey(order, req), Currency: req.Currency, Refund: rollbackAmount})
	if err != nil || resp == nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] CancelOrder failed bet_id=%s: %v", req.Username, req.BetID, req.BetID, err)
		return fail(req.Uuid, scUnknown)
	}
	clearRoundIfClosed(ctx, sc, venCode, req.Username, req.RoundID)
	saveCtx{sc}.dequeue(ctx, req.Username, req.BetID)

	res := ok(req.Uuid, req.Username, req.Currency, resp.Yuan, false)
	ords(sc).Save(ctx, &orders.Info{
		TransId: req.TransactionID, RoundID: req.RoundID, UserID: req.Username, Amount: trunc(rollbackAmount), Currency: req.Currency, TransType: "cancel",
		GameKey: req.GameCode, Balance: trunc(bal), BalanceNew: resp.Minor, CreateTime: time.Now(), Status: 2, IntTransId: sc.ID.String(), WalletLogId: idStr(resp.OrderID),
	}, req, res, "")
	return res
}

// rollbackTarget is the record the request undoes, in the spec's order (§5.6): refTransactionId alone when given;
// otherwise the round's latest bet or settle (its latest win when an amount is sent).
func rollbackTarget(ctx context.Context, sc *svc.ServiceContext, req ReqWalletRollback) *orders.Info {
	if req.RefTransactionId != "" {
		if o, _ := ords(sc).ByTransID(ctx, req.Username, req.RefTransactionId); o != nil && (o.TransType == "bet" || o.TransType == "settle") {
			return o
		}
		return nil
	}
	all, _ := ords(sc).List(ctx, req.Username) // newest first
	for _, o := range all {
		if o == nil || o.RoundID != req.RoundID || (o.TransType != "bet" && o.TransType != "settle") {
			continue
		}
		if req.Amount > 0 && (o.TransType != "settle" || o.BalanceNew <= o.Balance) {
			continue
		}
		return o
	}
	if req.Amount > 0 {
		return nil // no win to undo: refunding the bet instead would pay the player
	}
	// nothing cached for the round: the audit table, by the ids the request carries
	for _, id := range []string{req.ExternalTransactionID, req.BetID, req.RoundID} {
		if o, _ := ords(sc).LastByOrderID(ctx, req.Username, id); o != nil {
			return o
		}
	}
	return nil
}

// walletKey is the wallet order a record belongs to.
func walletKey(o *orders.Info, req ReqWalletRollback) string {
	if o.OrderID != "" {
		return o.OrderID
	}
	return req.BetID
}

func rollbackPayout(ctx context.Context, sc *svc.ServiceContext, req ReqWalletRollback, venCode string, bal float64, order *orders.Info, paid int64) any {
	key := walletKey(order, req)
	resp, err := sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: venCode, Username: req.Username, GameKey: req.GameCode, OrderKey: key,
		Currency: req.Currency, Category: 8, Amount: money.ToYuan(paid)})
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] taking the payout back failed bet_id=%s: %v", req.Username, req.TransactionID, key, err)
		return fail(req.Uuid, scUnknown)
	}
	res := ok(req.Uuid, req.Username, req.Currency, resp.Yuan, false)
	ords(sc).Save(ctx, &orders.Info{
		TransId: req.TransactionID, OrderID: key, RoundID: req.RoundID, UserID: req.Username, Amount: paid, Currency: req.Currency,
		TransType: "rollback", GameKey: req.GameCode, Balance: trunc(bal), BalanceNew: resp.Minor, CreateTime: time.Now(), Status: 2,
		IntTransId: sc.ID.String(), LastIntTransId: order.IntTransId, WalletLogId: idStr(resp.OrderID),
	}, req, res, "")
	return res
}

// ---- adjustment -----------------------------------------------------------------------------------

func WalletAdjustment(ctx context.Context, sc *svc.ServiceContext, _ *types.LuciferReq) any {
	var req ReqWalletAdjustment
	if !body(ctx, &req) {
		return fail(req.Uuid, scInvalid)
	}
	venCode := vlg.VenCodeOf(req.ProviderCode)
	bal, err := balance(ctx, sc, req.Username, venCode)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s] balance failed: %v", req.Username, err)
		return fail(req.Uuid, scNoUser)
	}
	// the round must have a record
	all, lerr := ords(sc).List(ctx, req.Username)
	found := false
	for _, o := range all {
		if o != nil && o.RoundID == req.RoundID {
			found = true
			break
		}
	}
	if lerr != nil || !found {
		return fail(req.Uuid, scNoTransaction)
	}
	if o, _ := ords(sc).ByTransID(ctx, req.Username, req.TransactionID); o != nil {
		return ok(req.Uuid, req.Username, req.Currency, bal, true)
	}
	if bal+req.Amount <= 0 {
		return fail(req.Uuid, scNoFunds)
	}
	// The adjustment is a bet of the opposite sign: a credit is a negative bet.
	nb, err := sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: venCode, Username: req.Username, GameKey: req.GameCode, OrderKey: req.TransactionID,
		RoundNo: req.RoundID, Currency: req.Currency, Amount: -req.Amount, At: betTime(req.Timestamp)})
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] adjustment failed: %v", req.Username, req.TransactionID, err)
		return fail(req.Uuid, scInvalid)
	}
	res := ok(req.Uuid, req.Username, req.Currency, nb.Yuan, false)
	ords(sc).Save(ctx, &orders.Info{
		TransId: req.TransactionID, OrderID: req.RoundID, RoundID: req.RoundID, UserID: req.Username, Amount: trunc(req.Amount), Currency: req.Currency,
		TransType: "adjust", GameKey: req.GameCode, Balance: nb.Minor, BalanceNew: nb.Minor, CreateTime: time.Now(), Status: 1,
		IntTransId: sc.ID.String(), WalletLogId: idStr(nb.OrderID),
	}, req, res, "")
	return res
}

// ---- batch_operation ------------------------------------------------------------------------------

// WalletBatchOperation runs the bet, win and rollback operations of one round. The answer is one player's balance, or the list of the
// players' balances when the batch names several.
func WalletBatchOperation(ctx context.Context, sc *svc.ServiceContext, _ *types.LuciferReq) any {
	// The legacy handler wrote an insufficient-funds answer for a rollback and then went on to write its final answer too, so the body is
	// two JSON objects back to back. The early answers are kept in prefix.
	var prefix []byte
	out := batchOperation(ctx, sc, &prefix)
	if len(prefix) == 0 {
		return out
	}
	b, _ := json.Marshal(out)
	return vendorhttp.RawJSON(append(prefix, b...))
}

func batchOperation(ctx context.Context, sc *svc.ServiceContext, prefix *[]byte) any {
	var req ReqWalletBatchOperation
	if !body(ctx, &req) {
		return fail(req.Uuid, scInvalid)
	}
	venCode := vlg.VenCodeOf(req.ProviderCode)
	userIndex := map[string]int{} // a player once, with the last balance
	data := make([]ResWalletData, 0, len(req.Data))

	for _, op := range req.Data {
		bal, err := balance(ctx, sc, op.Username, venCode)
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s] balance failed: %v", op.Username, err)
			return fail(req.Uuid, scNoUser)
		}
		idx, seen := userIndex[op.Username]
		if !seen {
			data = append(data, ResWalletData{Username: op.Username, Currency: op.Currency, Balance: bal})
			idx = len(data) - 1
			userIndex[op.Username] = idx
		}
		if o, _ := ords(sc).ByTransID(ctx, op.Username, op.TransactionId); o != nil {
			data[idx].Balance, data[idx].ReTransmission = bal, true
			continue
		}
		if bal < op.Amount {
			return fail(req.Uuid, scNoFunds)
		}

		switch strings.ToLower(op.OperateType) {
		case "bet":
			nb, err := sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: venCode, Username: op.Username, GameKey: req.GameCode, OrderKey: op.BetId,
				RoundNo: req.RoundID, Currency: op.Currency, Amount: op.Amount, At: betTime(op.Timestamp)})
			if err != nil || nb == nil {
				logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] batch CreateOrder failed bet_id=%s: %v", op.Username, op.BetId, op.BetId, err)
				return fail(req.Uuid, scUnknown)
			}
			ords(sc).Save(ctx, &orders.Info{
				TransId: op.TransactionId, OrderID: op.BetId, RoundID: req.RoundID, UserID: op.Username, Amount: trunc(op.Amount), Currency: op.Currency,
				TransType: "bet", GameKey: req.GameCode, Balance: trunc(bal), BalanceNew: nb.Minor, CreateTime: time.Now(), Status: 1,
				IntTransId: sc.ID.String(), WalletLogId: idStr(nb.OrderID),
			}, op, nil, "")
			if err := sc.LGQueue.Enqueue(ctx, op.Username, op.BetId); err != nil {
				logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] batch queueing the bet failed bet_id=%s: %v", op.Username, op.BetId, op.BetId, err)
			}
			sc.LGState.SetExternalID(ctx, op.Username, op.BetId, op.ExternalTransactionId)
			touchRound(ctx, sc, venCode, op.Username, req.RoundID)
			data[idx].Balance = nb.Yuan

		case "win":
			if bad := batchWin(ctx, sc, req, op, venCode, bal, &data[idx]); bad != nil {
				return bad
			}

		case "rollback":
			if bad := batchRollback(ctx, sc, req, op, venCode, bal, &data[idx], prefix); bad != nil {
				return bad
			}

		default:
			logx.WithContext(ctx).Infof("[cb|lucifergaming] batch unknown operateType=%s bet_id=%s", op.OperateType, op.BetId)
		}
	}

	var res any
	switch {
	case len(data) == 1:
		res = ok(req.Uuid, data[0].Username, data[0].Currency, data[0].Balance, false)
	case len(data) > 1:
		res = ResWalletV2{Uuid: req.Uuid, Status: scOK, Data: results{Results: data}}
	}
	// the batch itself leaves a summary record
	ords(sc).Save(ctx, &orders.Info{TransId: req.Uuid, RoundID: req.RoundID, TransType: "batch", CreateTime: time.Now(), IntTransId: sc.ID.String()}, req, res, "")
	return res
}

// batchWin settles one win operation. A bad request comes back as the answer to give; nil means carry on with the next operation.
func batchWin(ctx context.Context, sc *svc.ServiceContext, req ReqWalletBatchOperation, op ReqWalletBatchOperationData, venCode string, bal float64, out *ResWalletData) any {
	// A WIN keys off refTransactionId (the BET operation's transactionId): betId is often absent. The real order, and its betId (the
	// wallet order key), come from the cached BET.
	betOrder, _ := ords(sc).LastByOrderID(ctx, op.Username, op.BetId)
	if betOrder == nil && op.RefTransactionId != "" {
		betOrder, _ = ords(sc).ByTransID(ctx, op.Username, op.RefTransactionId)
	}
	settleBetID := op.BetId
	anchor := betOrder
	haveAnchor := op.BetId != ""
	if betOrder != nil && betOrder.OrderID != "" {
		settleBetID, haveAnchor = betOrder.OrderID, true
	} else if settleBetID == "" {
		// a respin or feature win: its BET was never sent as an operation, so the payout anchors to the round's original bet order
		if first, _ := ords(sc).FirstByRoundID(ctx, op.Username, req.RoundID); first != nil && first.OrderID != "" {
			settleBetID, haveAnchor, anchor = first.OrderID, true, first
		} else {
			settleBetID = op.ExternalTransactionId
		}
	}
	// the vendor may leave betamount out of win and END callbacks (always for a respin win): the anchored bet gives the real wager
	batchBetAmt := op.Betamount
	if batchBetAmt <= 0 && anchor != nil {
		batchBetAmt = money.ToYuan(anchor.Amount)
	}

	if op.ResultType == "END" {
		resp, _ := settle(ctx, sc, walletflow.SettleIn{VenCode: venCode, Username: op.Username, GameKey: req.GameCode, OrderKey: settleBetID, Currency: op.Currency, Payout: 0})
		if resp != nil {
			if resp.Minor != 0 {
				out.Balance = resp.Yuan
			}
			confirmValid(ctx, sc, req.GameCode, req.ProviderCode, settleBetID, op.Username, op.EffectiveTurnover, batchBetAmt)
			clearRoundIfClosed(ctx, sc, venCode, op.Username, req.RoundID)
		}
		return nil
	}

	// BET_WIN and BET_LOSE with no cached BET need the order created first
	if betOrder == nil && (op.ResultType == "BET_WIN" || op.ResultType == "BET_LOSE") {
		if bal < op.Betamount {
			return fail(req.Uuid, scNoFunds)
		}
		if _, err := sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: venCode, Username: op.Username, GameKey: req.GameCode, OrderKey: settleBetID,
			RoundNo: req.RoundID, Currency: op.Currency, Amount: op.Betamount, At: betTime(op.Timestamp)}); err != nil {
			return fail(req.Uuid, scUnknown)
		}
		haveAnchor = true
	}
	// A WIN that resolves to no recorded transaction fails: a credit is never made up.
	if !haveAnchor {
		logx.WithContext(ctx).Infof("[cb|lucifergaming|u=%s|k=%s] WIN cannot find its bet ref=%s round=%s: SC_TRANSACTION_NOT_EXISTS", op.Username, op.RefTransactionId, op.RefTransactionId, req.RoundID)
		return fail(req.Uuid, scNoTransaction)
	}

	amount := op.JackpotAmount + op.Amount
	resp, _ := settle(ctx, sc, walletflow.SettleIn{VenCode: venCode, Username: op.Username, GameKey: req.GameCode, OrderKey: settleBetID, Currency: op.Currency, Payout: amount})
	balance := bal
	if resp != nil && resp.Minor != 0 {
		balance = resp.Yuan
	} else if amount != 0 {
		// The round is already settled (a respin or feature win): roll the cumulative payout back and settle again with it plus this win.
		// If that fails, fall back to a direct credit (a create of 0 and a settle of the amount).
		logx.WithContext(ctx).Infof("[cb|lucifergaming|u=%s|k=%s] multiple settle: rollback and resettle, game %s", op.Username, settleBetID, req.GameCode)
		prev := roundSettledPayout(ctx, sc, op.Username, req.RoundID)
		_, rbErr := sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: venCode, Username: op.Username, GameKey: req.GameCode, OrderKey: settleBetID, Currency: op.Currency, Category: 8, Amount: prev})
		var re *walletflow.Balance
		var reErr error
		if rbErr == nil {
			re, reErr = sc.Flow.Settle(ctx, walletflow.SettleIn{VenCode: venCode, Username: op.Username, GameKey: req.GameCode, OrderKey: settleBetID, Currency: op.Currency, Payout: prev + amount})
		}
		if rbErr != nil || reErr != nil || re == nil {
			logx.WithContext(ctx).Infof("[cb|lucifergaming|u=%s|k=%s] rollback and resettle failed, falling back to a direct credit (%.4f): rb=%v settle=%v", op.Username, settleBetID, amount, rbErr, reErr)
			cr, cErr := sc.Flow.Direct(ctx, walletflow.DirectIn{VenCode: venCode, Username: op.Username, GameKey: req.GameCode, OrderKey: op.ExternalTransactionId, RoundNo: req.RoundID, Currency: op.Currency, Amount: amount})
			if cErr != nil || cr == nil {
				return fail(req.Uuid, scUnknown)
			}
			balance, resp = cr.Yuan, cr
		} else {
			balance, resp = re.Yuan, re
		}
	}
	// The valid bet applies once per round, whichever path settled it.
	confirmValid(ctx, sc, req.GameCode, req.ProviderCode, settleBetID, op.Username, op.EffectiveTurnover, batchBetAmt)
	walletLog := ""
	if resp != nil {
		walletLog = idStr(resp.OrderID)
	}
	ords(sc).Save(ctx, &orders.Info{
		TransId: op.TransactionId, OrderID: settleBetID, UserID: op.Username, RoundID: req.RoundID, Amount: trunc(batchBetAmt), Currency: op.Currency,
		TransType: "settle", GameKey: req.GameCode, Balance: trunc(bal), BalanceNew: trunc(balance), CreateTime: time.Now(), Status: 3,
		IntTransId: sc.ID.String(), WalletLogId: walletLog,
	}, op, nil, "")
	out.Balance = balance
	clearRoundIfClosed(ctx, sc, venCode, op.Username, req.RoundID)
	return nil
}

// batchRollback undoes one operation. A bad request comes back as the answer to give; nil means carry on.
func batchRollback(ctx context.Context, sc *svc.ServiceContext, req ReqWalletBatchOperation, op ReqWalletBatchOperationData, venCode string, bal float64, out *ResWalletData, prefix *[]byte) any {
	// A ROLLBACK keys off refTransactionId (the transaction to undo), not betId, which is often absent; then betId, then the round.
	var first *orders.Info
	if op.RefTransactionId != "" {
		first, _ = ords(sc).ByTransID(ctx, op.Username, op.RefTransactionId)
	}
	if first == nil && op.BetId != "" {
		first, _ = ords(sc).LastByOrderID(ctx, op.Username, op.BetId)
	}
	if first == nil {
		first, _ = ords(sc).LastByOrderID(ctx, op.Username, req.RoundID)
	}
	if first == nil {
		logx.WithContext(ctx).Errorf("[cb|lucifergaming|u=%s|k=%s] batch rollback: order not found bet_id=%s ref_txn=%s round=%s", op.Username, op.BetId, op.BetId, op.RefTransactionId, req.RoundID)
		return fail(req.Uuid, scNoTransaction)
	}
	// the order's own OrderID (the real betId) is what is rolled back, not op.BetId
	settleBetID := first.OrderID
	if settleBetID == "" {
		settleBetID = op.BetId
	}
	// the legacy amount: the stored minor units divided as integers, so a fraction of a unit is dropped
	rollbackAmount := float64(first.Amount / money.Scale)
	if rollbackAmount >= bal {
		// answered at once, and the operation is left (the legacy continue)
		b, _ := json.Marshal(fail(req.Uuid, scNoFunds))
		*prefix = append(*prefix, b...)
		return nil
	}
	resp, err := sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: venCode, Username: op.Username, GameKey: req.GameCode, OrderKey: settleBetID, Currency: op.Currency, Category: 8, Amount: rollbackAmount})
	if err != nil {
		resp, _ = sc.Flow.Cancel(ctx, walletflow.CancelIn{VenCode: venCode, Username: op.Username, GameKey: req.GameCode, OrderKey: settleBetID, Currency: op.Currency, Refund: rollbackAmount})
	}
	if resp != nil && resp.Minor != 0 {
		out.Balance = resp.Yuan
	}
	saveCtx{sc}.dequeue(ctx, op.Username, settleBetID)
	clearRoundIfClosed(ctx, sc, venCode, op.Username, req.RoundID)
	return nil
}

func idStr(id int64) string { return strconv.FormatInt(id, 10) }
