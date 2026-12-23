package awc

import (
	"context"

	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vawc "oa.98ent.com/p9/game-connector/pkg/vendors/awc"

	"github.com/zeromicro/go-zero/core/logx"
)

// The actions here follow a bet: settle it, undo or redo that, or pay money that has no bet. None of them
// answers with a balance, and all of them answer 0000 even when a txn failed (the legacy behavior; the failure is
// in the log and the audit table).

// confirmValid records the valid turnover AWC sent with a settle (turnover). It is capped at the stake, and a
// failure is only logged: the settle went through, and the platform fixes valid amounts afterwards.
//
// The settle action also stores the turnover and queues the bet (see queueValidBet) for the sweeper to confirm again later.
func (h handler) confirmValid(ctx context.Context, user string, t vawc.Txn, orderKey string, stake float64) {
	err := h.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: orderKey, Valid: t.Turnover, BetCap: stake})
	if err != nil {
		logx.WithContext(ctx).Infof("%s confirm valid failed (ignored): %v", tag(user, orderKey), err)
	}
}

// stakeOf is the stake of the bet as we booked it, or the txn's own betAmount when we never saw the bet.
func (p *snapshot) stakeOf(ctx context.Context, user, id string, t vawc.Txn) float64 {
	if o := p.get(ctx, user, id); o != nil {
		return money.ToYuan(o.Amount)
	}
	return t.BetAmount
}

// ---- settle / unsettle / resettle -----------------------------------------------------------------

// settle pays winAmount (the whole payout, stake included) on the bet: BET to SETTLE. AWC reuses the bet's
// platformTxId here, so the duplicate check is on "settle_"+id, not on the bet's own entry.
func (h handler) settle(ctx context.Context) any {
	txns := h.msg.Txns
	if len(txns) == 0 {
		return noBal()
	}
	return h.locked(ctx, distinctUsers(txns), func(ctx context.Context) any {
		p := h.snapshot()
		for _, t := range txns {
			user, id := t.UserId, t.PlatformTxId
			settleID := "settle_" + id
			if p.dedup(ctx, user, settleID, id) != nil {
				continue
			}
			stake := p.stakeOf(ctx, user, id, t)
			// The wallet names the order by the bet's key, not by this settle's.
			b, err := h.f.Settle(ctx, walletflow.SettleIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id, Currency: t.Currency, Payout: t.WinAmount})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s settle failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, settleID, t, "SettleOrder failed: "+err.Error())
				continue
			}
			h.confirmValid(ctx, user, t, id, stake)
			h.queueValidBet(ctx, user, t, id)
			h.save(ctx, user, t, &orders.Info{TransId: settleID, OrderID: t.RoundId, RoundID: t.RoundId, Amount: money.ToMinor(t.WinAmount), TransType: "settle",
				GameKey: t.GameCode, BalanceNew: b.Minor, Status: orders.StatusSettled, WalletLogId: logID(b)})
		}
		return noBal()
	})
}

// unsettle takes the payout of a settle back: SETTLE to BET. The bet's own stake is untouched.
func (h handler) unsettle(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return noBal()
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			unsettleID := "unsettle_" + id
			if p.dedup(ctx, user, unsettleID, "settle_"+id) != nil {
				continue
			}
			win := 0.0
			if o := p.get(ctx, user, "settle_"+id); o != nil {
				win = money.ToYuan(o.Amount)
			}
			b, err := h.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id,
				Currency: t.Currency, Category: rollbackCategory, Amount: win})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s unsettle failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, unsettleID, t, "RollbackOrder failed: "+err.Error())
				continue
			}
			h.save(ctx, user, t, &orders.Info{TransId: unsettleID, OrderID: t.RoundId, RoundID: t.RoundId, TransType: "unsettle", GameKey: t.GameCode,
				BalanceNew: b.Minor, Status: orders.StatusOpen})
		}
		return noBal()
	})
}

// resettle replaces the result of a settled bet (it stays SETTLE): take the old payout back, then pay the new one
// on the same bet, so the balance moves by newWinAmount - oldWinAmount. The "settle_" entry is rewritten with the
// new payout, so a later unsettle, voidSettle or resettle works from the new figure.
func (h handler) resettle(ctx context.Context) any {
	txns := h.msg.Txns
	if len(txns) == 0 {
		return noBal()
	}
	return h.locked(ctx, distinctUsers(txns), func(ctx context.Context) any {
		p := h.snapshot()
		for _, t := range txns {
			user, id := t.UserId, t.PlatformTxId
			resettleID, settleID := "resettle_"+id, "settle_"+id
			if p.dedup(ctx, user, resettleID, id) != nil {
				continue
			}
			oldWin := 0.0
			if o := p.get(ctx, user, settleID); o != nil {
				oldWin = money.ToYuan(o.Amount)
			}
			stake := p.stakeOf(ctx, user, id, t)
			if _, err := h.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id,
				Currency: t.Currency, Category: rollbackCategory, Amount: oldWin}); err != nil {
				logx.WithContext(ctx).Errorf("%s resettle: rollback failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, resettleID, t, "RollbackOrder failed: "+err.Error())
				continue
			}
			b, err := h.f.Settle(ctx, walletflow.SettleIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id, Currency: t.Currency, Payout: t.WinAmount})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s resettle: settle failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, resettleID, t, "SettleOrder failed: "+err.Error())
				continue
			}
			h.confirmValid(ctx, user, t, id, stake)
			for _, key := range []string{settleID, resettleID} {
				typ := "settle"
				if key == resettleID {
					typ = "resettle"
				}
				h.save(ctx, user, t, &orders.Info{TransId: key, OrderID: t.RoundId, RoundID: t.RoundId, Amount: money.ToMinor(t.WinAmount), TransType: typ,
					GameKey: t.GameCode, BalanceNew: b.Minor, Status: orders.StatusSettled, WalletLogId: logID(b)})
			}
		}
		return noBal()
	})
}

// ---- voidSettle / unvoidSettle --------------------------------------------------------------------

// voidSettle voids a settled bet (SETTLE to VOID): the settle's payout is taken back, then the bet itself is
// cancelled and its stake given back (the stake was spent by the settle, so the cancel returns what the bet
// had cost).
func (h handler) voidSettle(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return noBal()
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			voidID := "voidsettle_" + id
			if p.dedup(ctx, user, voidID, "settle_"+id) != nil {
				continue
			}
			gross := 0.0 // a losing bet paid nothing, so there is nothing to take back
			if o := p.get(ctx, user, "settle_"+id); o != nil {
				gross = money.ToYuan(o.Amount)
			}
			stake := p.stakeOf(ctx, user, id, t)
			if _, err := h.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id,
				Currency: t.Currency, Category: rollbackCategory, Amount: gross}); err != nil {
				logx.WithContext(ctx).Errorf("%s voidSettle: rollback failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, voidID, t, "RollbackOrder failed: "+err.Error())
				continue
			}
			b, err := h.f.Cancel(ctx, walletflow.CancelIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id, Currency: t.Currency, Refund: stake})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s voidSettle: cancel failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, voidID, t, "CancelOrder failed: "+err.Error())
				continue
			}
			h.save(ctx, user, t, &orders.Info{TransId: voidID, OrderID: t.RoundId, RoundID: t.RoundId, TransType: "void_settle", GameKey: t.GameCode,
				BalanceNew: b.Minor, Status: orders.StatusCancelled, WalletLogId: logID(b)})
		}
		return noBal()
	})
}

// unvoidSettle re-applies a voided settlement (VOID to SETTLE). The legacy gateway paid betAmount against a fresh
// order key "unvoidsettle_"+id; AWC's unvoidSettle message carries no betAmount, so in practice this moves 0.
func (h handler) unvoidSettle(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return noBal()
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		for _, t := range h.msg.Txns {
			id := "unvoidsettle_" + t.PlatformTxId
			if p.dedup(ctx, user, id, "voidsettle_"+t.PlatformTxId) != nil {
				continue
			}
			h.credit(ctx, user, t, id, t.GameKey(), t.RoundId, t.BetAmount, &orders.Info{
				TransId: id, OrderID: t.PlatformTxId, RoundID: t.RoundId, TransType: "unvoid_settle", GameKey: t.GameCode})
		}
		return noBal()
	})
}

// ---- betNSettle / cancelBetNSettle ----------------------------------------------------------------

// betNSettle is a bet and its settle in one call (final status SETTLE). The wallet order is "bet_"+id, the
// order list entry is the bare id.
func (h handler) betNSettle(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return errResp("missing txns")
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		var balance float64
		found := false
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			orderKey := "bet_" + id
			if c := p.get(ctx, user, id); c != nil {
				balance, found = money.ToYuan(c.BalanceNew), true
				continue
			}
			before, err := h.balance(ctx, user)
			if err != nil {
				logx.WithContext(ctx).Errorf("%s betNSettle: balance failed: %v", tag(user, id), err)
				continue
			}
			if t.RequireAmount > 0 && before.Yuan < t.RequireAmount {
				logx.WithContext(ctx).Errorf("%s betNSettle: balance %v is below requireAmount %v", tag(user, id), before.Yuan, t.RequireAmount)
				continue
			}
			if _, err := h.f.Bet(ctx, walletflow.BetIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: orderKey,
				RoundNo: t.RoundId, Currency: t.Currency, Amount: t.BetAmount}); err != nil {
				logx.WithContext(ctx).Errorf("%s betNSettle: bet failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, orderKey, t, "CreateOrder failed: "+err.Error())
				continue
			}
			after, err := h.f.Settle(ctx, walletflow.SettleIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: orderKey, Currency: t.Currency, Payout: t.WinAmount})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s betNSettle: settle failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, orderKey, t, "SettleOrder failed: "+err.Error())
				continue
			}
			h.confirmValid(ctx, user, t, orderKey, t.BetAmount)
			h.save(ctx, user, t, &orders.Info{TransId: id, OrderID: id, RoundID: t.RoundId, Amount: money.ToMinor(t.BetAmount), TransType: "bet_settle", GameKey: t.GameCode,
				Balance: before.Minor, BalanceNew: after.Minor, Status: orders.StatusSettled, WalletLogId: logID(after)})
			balance, found = after.Yuan, true
		}
		if !found {
			return errResp("betNSettle failed")
		}
		return balanceOnly(balance)
	})
}

func (h handler) cancelBetNSettle(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return errResp("missing txns")
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		var balance float64
		found := false
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			cancelID := "cancel_bns_" + id
			if c := p.dedup(ctx, user, cancelID, "bet_"+id); c != nil {
				balance, found = money.ToYuan(c.BalanceNew), true
				continue
			}
			b, err := h.f.Cancel(ctx, walletflow.CancelIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: "bet_" + id, Currency: t.Currency, Refund: t.BetAmount})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s cancelBetNSettle failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, cancelID, t, "CancelOrder failed: "+err.Error())
				continue
			}
			h.save(ctx, user, t, &orders.Info{TransId: cancelID, OrderID: id, RoundID: t.RoundId, Amount: money.ToMinor(t.BetAmount), TransType: "cancel", GameKey: t.GameCode,
				BalanceNew: b.Minor, Status: orders.StatusCancelled, WalletLogId: logID(b)})
			balance, found = b.Yuan, true
		}
		if !found {
			return errResp("cancel failed")
		}
		return balanceOnly(balance)
	})
}

// ---- money with no bet: freeSpin / give / refund --------------------------------------------------

// credit pays amount to the player with no bet to settle against (Flow.Direct: an order of 0 settled at once) and
// records it as o. Used where the legacy gateway called SettleOrder on a key that no CreateOrder had opened; the
// wallet service rejects that (it settles an existing order by its id), so those credits never reached the player.
func (h handler) credit(ctx context.Context, user string, t vawc.Txn, key, gameKey, roundNo string, amount float64, o *orders.Info) {
	b, err := h.f.Direct(ctx, walletflow.DirectIn{VenCode: vawc.Code, Username: user, GameKey: gameKey, OrderKey: key, RoundNo: roundNo, Currency: t.Currency, Amount: amount})
	if err != nil {
		logx.WithContext(ctx).Errorf("%s credit of %v failed: %v", tag(user, key), amount, err)
		h.failed(ctx, user, roundNo, key, t, "DirectCredit failed: "+err.Error())
		return
	}
	o.Amount, o.BalanceNew, o.Status, o.WalletLogId = money.ToMinor(amount), b.Minor, orders.StatusSettled, logID(b)
	h.save(ctx, user, t, o)
}

// freeSpin credits the winnings of a free spin (betAmount is 0).
func (h handler) freeSpin(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return noBal()
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			if p.get(ctx, user, id) != nil {
				continue
			}
			h.credit(ctx, user, t, id, t.GameKey(), t.RoundId, t.WinAmount, &orders.Info{
				TransId: id, OrderID: id, RoundID: t.RoundId, TransType: "free_spin", GameKey: t.GameCode})
		}
		return noBal()
	})
}

// promoGame is the game key promotion bonuses are booked under (it has to exist in t_game for AWC).
const promoGame = "PROMO"

// give credits a promotion bonus. Its unique key is promotionTxId (platformTxId when AWC sends none).
func (h handler) give(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return noBal()
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		for _, t := range h.msg.Txns {
			id := t.PromotionTxId
			if id == "" {
				id = t.PlatformTxId
			}
			if p.get(ctx, user, id) != nil {
				continue
			}
			h.credit(ctx, user, t, id, promoGame, t.PromotionId, t.Amount, &orders.Info{
				TransId: id, OrderID: id, RoundID: t.PromotionId, TransType: "give", GameKey: t.Platform})
		}
		return noBal()
	})
}

// refund repays a bet older than 24 hours: winAmount (stake included) goes back to the player. AWC sends it under
// a new platformTxId and links the original bet with refundPlatformTxId.
func (h handler) refund(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return noBal()
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			if p.get(ctx, user, id) != nil {
				continue
			}
			h.credit(ctx, user, t, id, t.GameKey(), t.RoundId, t.WinAmount, &orders.Info{
				TransId: id, OrderID: id, RoundID: t.RoundId, TransType: "refund", GameKey: t.GameCode})
		}
		return noBal()
	})
}

// queueValidBet is the self-heal net of a settle: the turnover is stored by the bet's key and the bet queued for the sweeper, which
// confirms the valid bet again. It runs whether or not the confirm above worked, so one that was silently lost is retried; a confirm
// sets the value, and the queue keeps a bet's first enqueue time, so queueing a bet that is confirmed already is harmless. Best
// effort: the settle itself went through.
func (h handler) queueValidBet(ctx context.Context, user string, t vawc.Txn, orderKey string) {
	if h.sc.AWCQueue == nil {
		return
	}
	if err := h.sc.AWC.StoreBet(ctx, orderKey, vawc.StoredBet{PlayerID: user, RoundNo: t.RoundId, GameKey: t.GameKey(), ValidAmount: t.Turnover}); err != nil {
		logx.WithContext(ctx).Infof("%s store bet data failed: %v", tag(user, orderKey), err)
		return
	}
	if err := h.sc.AWCQueue.Enqueue(ctx, user, orderKey); err != nil {
		logx.WithContext(ctx).Infof("%s enqueue valid bet failed: %v", tag(user, orderKey), err)
	}
}
