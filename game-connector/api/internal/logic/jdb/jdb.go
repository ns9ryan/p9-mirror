// Package jdb holds the logic behind JDB's seamless wallet: one endpoint whose "action" names the operation (see
// api/vendors/jdb.api).
//
// A bet is the order named by its key (historyId, or transferId for a bet that is paid later); a settle names the bets it
// pays in refTransferIds and is itself identified by its transferId, kept as a field of the bet's "paid" marker so a
// settle JDB repeats is not paid twice, and a later settle adds to what was paid. Every answer is HTTP 200.
package jdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vjdb "oa.98ent.com/p9/game-connector/pkg/vendors/jdb"

	"github.com/zeromicro/go-zero/core/logx"
)

// JDB status codes.
const (
	stOK         = "0000"
	stFail       = "9999"
	stBusy       = "9012" // JDB retries
	stNoData     = "9015"
	stBadAction  = "9007"
	stDenied     = "9001"
	stNoBalance  = "6006"
	stCantCancel = "6101" // action 4 only: JDB recovers the history instead
	stEmptyX     = "9004"
	stBadX       = "9006"
)

const (
	gameActivity = "ACTIVITY"
	gameFreeSpin = "FREESPIN"
)

type req struct {
	Action         int     `json:"action"`
	TransferID     int64   `json:"transferId"`
	HistoryID      string  `json:"historyId"`
	Uid            string  `json:"uid"`
	Currency       string  `json:"currency"`
	GType          int     `json:"gType"`
	MType          int     `json:"mType"`
	GameRoundSeqNo string  `json:"gameRoundSeqNo"`
	Amount         float64 `json:"amount"`
	Bet            float64 `json:"bet"`
	MB             float64 `json:"mb"`
	Win            float64 `json:"win"`
	ValidBet       float64 `json:"validBet"`
	RoundClosed    bool    `json:"roundClosed"`
	RefTransferIDs []int64 `json:"refTransferIds"`
	RefTransferID  int64   `json:"refTransferId"`
	TotalBet       float64 `json:"totalBet"`
	MainWin        float64 `json:"mainWin"` // action 20
}

func (r *req) game() string { return fmt.Sprintf("%d-%d", r.GType, r.MType) }

type rsp struct {
	Status  string `json:"status"`
	Balance any    `json:"balance,omitempty"`
	ErrText string `json:"err_text"`
}

type result struct {
	status string
	bal    float64
	text   string
}

func ok(bal float64) result                  { return result{status: stOK, bal: bal} }
func fail(st, text string, b float64) result { return result{status: st, bal: b, text: text} }

func lessAmt(a, b float64) bool { return money.ToMinor(a) < money.ToMinor(b) }

// BadBody is what a request that cannot be read gets.
var BadBody = reply(0, fail(stBadX, "bad request", 0))

// reply answers HTTP 200 always: a 4xx makes JDB treat the call as failed and skip its cancel.
func reply(action int, r result) any {
	out := rsp{Status: r.status, ErrText: r.text}
	bal := money.FloorBal(r.bal, 2) // never show more than the player can spend
	switch action {
	case 6, 12, 16, 19:
		out.Balance = bal
	case 4, 8, 9, 10, 11, 20:
		out.Balance = strconv.FormatFloat(bal, 'f', -1, 64)
	}
	return out
}

type call struct {
	sc   *svc.ServiceContext
	f    *walletflow.Flow
	user string
	r    *req
}

// Callback is the one endpoint.
func Callback(ctx context.Context, sc *svc.ServiceContext, in *types.JdbReq) any {
	cfg, err := vendorcfg.Load[vjdb.Config](ctx, sc.VendorCfg, vjdb.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|jdb] no config: %v", err)
		return reply(0, fail(stBadX, "not configured", 0))
	}
	if ip := middleware.IPFrom(ctx); !cfg.IPAllowed(ip) {
		logx.WithContext(ctx).Infof("[cb|jdb] rejected ip=%s", ip)
		return reply(0, fail(stDenied, "ip not allowed", 0))
	}
	if in.X == "" {
		return reply(0, fail(stEmptyX, "empty x", 0))
	}
	plain, err := vjdb.Decrypt(in.X, cfg.Key, cfg.IV)
	var r req
	if err != nil || json.Unmarshal([]byte(plain), &r) != nil || r.Uid == "" {
		logx.WithContext(ctx).Infof("[cb|jdb] bad payload: %v", err)
		return reply(0, fail(stBadX, "decrypt failed", 0))
	}
	c := &call{sc: sc, f: sc.Flow, user: strings.ToLower(r.Uid), r: &r}
	logx.WithContext(ctx).Infof("[cb|jdb|u=%s|k=%d] action=%d body=%s", c.user, r.TransferID, r.Action, plain)
	switch r.Action {
	case 6:
		return reply(6, c.balance(ctx))
	case 17: // free-spin history: informational, nothing to book
		return reply(17, ok(0))
	case 4, 8, 9, 10, 11, 12, 13, 14, 15, 16, 19, 20:
	default:
		return reply(r.Action, fail(stBadAction, "unknown action", 0))
	}
	var res result
	if err := c.f.WithUser(ctx, walletflow.ParseUsername(c.user), func(ctx context.Context) error { res = c.run(ctx); return nil }); err != nil {
		logx.WithContext(ctx).Errorf("[cb|jdb|u=%s] lock failed: %v", c.user, err)
		return reply(r.Action, fail(stBusy, "lock timeout", 0))
	}
	logx.WithContext(ctx).Infof("[cb|jdb|u=%s|k=%d] action=%d -> %s %s", c.user, r.TransferID, r.Action, res.status, res.text)
	return reply(r.Action, res)
}

func (c *call) run(ctx context.Context) result {
	r := c.r
	switch r.Action {
	case 8:
		return c.betNSettle(ctx, r.HistoryID, math.Max(r.MB, -r.Bet), 0)
	case 20: // the balance check leaves out the main game's win
		return c.betNSettle(ctx, r.HistoryID, -r.Bet, r.MainWin)
	case 4:
		return c.cancelKeys(ctx, []string{r.HistoryID}, stCantCancel)
	case 9:
		return c.placeBet(ctx, r.GameRoundSeqNo)
	case 13: // PrepayBalance: the withdrawn amount is the stake
		return c.placeBet(ctx, "")
	case 10:
		return c.settleRefs(ctx, r.RefTransferIDs, r.Amount, r.ValidBet, r.RoundClosed)
	case 14:
		return c.settleRefs(ctx, r.RefTransferIDs, r.Amount, r.TotalBet, true)
	case 11:
		return c.cancelKeys(ctx, refKeys(r.RefTransferIDs), stBusy)
	case 15:
		return c.cancelKeys(ctx, refKeys([]int64{r.RefTransferID}), stBusy)
	case 12:
		return c.move(ctx, "a12_", gameActivity, 0, r.Amount)
	case 16:
		return c.move(ctx, "a16_", gameFreeSpin, 0, r.Amount)
	}
	return c.move(ctx, "a19_", r.game(), r.Amount, 0) // 19: a tip is a stake that pays nothing
}

func refKeys(ids []int64) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, strconv.FormatInt(id, 10))
	}
	return out
}

func (c *call) queryBal(ctx context.Context) (*walletflow.Balance, bool) {
	ccy := c.r.Currency
	if ccy == "" {
		ccy = "USD"
	}
	b, err := c.f.BalanceOf(ctx, vjdb.Code, c.user, ccy)
	if err != nil || b.Code != int32(wallet.Code_SUCCESS) {
		logx.WithContext(ctx).Errorf("[cb|jdb|u=%s] balance query failed: %v", c.user, err)
		return nil, false
	}
	return b, true
}

func (c *call) balance(ctx context.Context) result {
	b, ok2 := c.queryBal(ctx)
	if !ok2 {
		return fail(stFail, "balance query failed", 0)
	}
	return ok(b.Yuan)
}

func (c *call) save(ctx context.Context, game, transID, roundID, transType string, status int, amount float64, before, after *walletflow.Balance, logID int64) {
	now := time.Now()
	var b int64
	if before != nil {
		b = before.Minor
	}
	c.f.Orders().Save(ctx, &orders.Info{
		TransId: transID, OrderID: transID, RoundID: roundID, UserID: c.user, GameID: game, GameKey: game, Amount: money.ToMinor(amount), Currency: c.r.Currency,
		TransType: transType, Balance: b, BalanceNew: after.Minor, Status: status, IntTransId: c.sc.ID.String(), WalletLogId: strconv.FormatInt(logID, 10),
		CreateTime: now, UpdateTime: now,
	}, c.r, nil, "")
}

func (c *call) failed(ctx context.Context, roundID, transID, reason string) {
	c.f.Orders().Failed(ctx, &orders.Info{IntTransId: c.sc.ID.String(), UserID: c.user, RoundID: roundID, TransId: transID}, c.r, reason)
}

func (c *call) confirmValid(ctx context.Context, game, key string, valid float64) {
	if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vjdb.Code, Username: c.user, GameKey: game, OrderKey: key, Valid: valid, BetCap: math.Max(valid, 0)}); err != nil {
		logx.WithContext(ctx).Infof("[cb|jdb|u=%s|k=%s] confirm valid failed (ignored): %v", c.user, key, err)
	}
}

func invalidStatus(err error) bool {
	var be *wallet.BizError
	return err != nil && errors.As(err, &be) && be.Code == wallet.Code_INVALID_ORDER_STATUS
}

// betNSettle takes the stake and settles at once. need is the balance the player must have to bet, deduct what is
// left out of the balance for that check.
func (c *call) betNSettle(ctx context.Context, key string, need, deduct float64) result {
	r := c.r
	stake := math.Abs(r.Bet)
	if key == "" {
		return fail(stFail, "missing historyId", 0)
	}
	if o, _ := c.f.Orders().ByTransID(ctx, c.user, key); o != nil {
		return ok(money.ToYuan(o.BalanceNew))
	}
	if c.sc.JDB.WasCancelled(ctx, c.user, key) {
		return fail(stFail, "already cancelled", 0)
	}
	before, ok2 := c.queryBal(ctx)
	if !ok2 {
		return fail(stFail, "balance query failed", 0)
	}
	if lessAmt(before.Yuan-deduct, need) {
		return fail(stNoBalance, "balance not enough", before.Yuan)
	}
	game := r.game()
	if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vjdb.Code, Username: c.user, GameKey: game, OrderKey: key, RoundNo: key, Currency: r.Currency, Amount: stake}); err != nil {
		logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] bet failed: %v", c.user, key, err)
		c.failed(ctx, key, key, "CreateOrder failed: "+err.Error())
		return fail(stFail, "bet failed", before.Yuan)
	}
	after, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vjdb.Code, Username: c.user, GameKey: game, OrderKey: key, Currency: r.Currency, Payout: r.Win})
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] settle failed: %v", c.user, key, err)
		c.failed(ctx, key, key, "SettleOrder failed: "+err.Error())
		if _, cerr := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vjdb.Code, Username: c.user, GameKey: game, OrderKey: key, Currency: r.Currency, Refund: stake}); cerr != nil {
			logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] compensating cancel failed: %v", c.user, key, cerr)
		}
		return fail(stFail, "settle failed", before.Yuan)
	}
	c.sc.JDB.MarkPaid(ctx, c.user, key, "settle", money.ToMinor(r.Win))
	c.confirmValid(ctx, game, key, stake)
	c.save(ctx, game, key, key, "settle", orders.StatusSettled, stake, before, after, after.OrderID)
	return ok(after.Yuan)
}

// placeBet takes a stake; the order is named by the call's transferId.
func (c *call) placeBet(ctx context.Context, round string) result {
	r := c.r
	key := strconv.FormatInt(r.TransferID, 10)
	if round == "" {
		round = key
	}
	if o, _ := c.f.Orders().ByTransID(ctx, c.user, key); o != nil {
		return ok(money.ToYuan(o.BalanceNew))
	}
	if c.sc.JDB.WasCancelled(ctx, c.user, key) {
		return fail(stFail, "already cancelled", 0)
	}
	before, ok2 := c.queryBal(ctx)
	if !ok2 {
		return fail(stFail, "balance query failed", 0)
	}
	if lessAmt(before.Yuan, r.Amount) {
		return fail(stNoBalance, "balance not enough", before.Yuan)
	}
	game := r.game()
	after, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vjdb.Code, Username: c.user, GameKey: game, OrderKey: key, RoundNo: round, Currency: r.Currency, Amount: r.Amount})
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] bet failed: %v", c.user, key, err)
		c.failed(ctx, round, key, "CreateOrder failed: "+err.Error())
		return fail(stFail, "bet failed", before.Yuan)
	}
	c.save(ctx, game, key, round, "bet", orders.StatusOpen, r.Amount, before, after, after.OrderID)
	return ok(after.Yuan)
}

// settleRefs pays the bets a settle names: amount goes to the first, the others are settled with 0. A bet that was
// settled before has that payout taken back first and the total paid again.
func (c *call) settleRefs(ctx context.Context, refs []int64, amount, valid float64, closed bool) result {
	r := c.r
	if len(refs) == 0 {
		return fail(stFail, "no refTransferIds", 0)
	}
	field := strconv.FormatInt(r.TransferID, 10)
	last := -1.0
	for i, id := range refs {
		key := strconv.FormatInt(id, 10)
		if c.sc.JDB.HasSettle(ctx, c.user, key, field) {
			continue // this settle was already applied (JDB retry)
		}
		orig, _ := c.f.Orders().ByTransID(ctx, c.user, key)
		if orig == nil {
			logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] settle: bet not found (settle %s)", c.user, key, field)
			return fail(stNoData, "bet not found", 0)
		}
		stake, payout := money.ToYuan(orig.Amount), 0.0
		if i == 0 {
			payout = amount
		}
		total, rolledBack := payout, false
		if prior, settled := c.sc.JDB.PaidSum(ctx, c.user, key); settled {
			if _, err := c.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vjdb.Code, Username: c.user, GameKey: orig.GameKey, OrderKey: key, Currency: r.Currency, Amount: money.ToYuan(prior)}); err != nil && !invalidStatus(err) {
				logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] settle rollback failed: %v", c.user, key, err)
				c.failed(ctx, orig.RoundID, key, "RollbackOrder failed: "+err.Error())
				return fail(stBusy, "rollback failed", 0)
			}
			total += money.ToYuan(prior)
			rolledBack = true
		}
		s, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vjdb.Code, Username: c.user, GameKey: orig.GameKey, OrderKey: key, Currency: r.Currency, Payout: total})
		if err != nil && !rolledBack && invalidStatus(err) {
			logx.WithContext(ctx).Infof("[cb|jdb|u=%s|k=%s] settle already applied in the wallet", c.user, key)
			c.sc.JDB.MarkPaid(ctx, c.user, key, field, money.ToMinor(payout))
			continue
		}
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] settle failed: %v", c.user, key, err)
			c.failed(ctx, orig.RoundID, key, "SettleOrder failed: "+err.Error())
			return fail(stBusy, "settle failed", 0)
		}
		c.sc.JDB.MarkPaid(ctx, c.user, key, field, money.ToMinor(payout))
		last = s.Yuan
		if closed { // a valid amount is written once and capped at the stake, so the turnover is spread over the bets
			v := math.Min(valid, stake)
			valid -= v
			c.confirmValid(ctx, orig.GameKey, key, v)
		}
	}
	return c.finish(ctx, last)
}

func (c *call) finish(ctx context.Context, last float64) result {
	if last >= 0 {
		return ok(last)
	}
	b, ok2 := c.queryBal(ctx)
	if !ok2 {
		return fail(stBusy, "balance query failed", 0)
	}
	return ok(b.Yuan)
}

// cancelKeys cancels bets (taking a payout back first). rollbackFail is the status for a rollback that fails.
func (c *call) cancelKeys(ctx context.Context, keys []string, rollbackFail string) result {
	r := c.r
	last := -1.0
	for _, key := range keys {
		cancelID := key + "|cancel"
		if o, _ := c.f.Orders().ByTransID(ctx, c.user, cancelID); o != nil {
			continue
		}
		orig, _ := c.f.Orders().ByTransID(ctx, c.user, key)
		if orig == nil {
			logx.WithContext(ctx).Infof("[cb|jdb|u=%s|k=%s] cancel: nothing booked, acknowledging", c.user, key)
			c.sc.JDB.MarkCancelled(ctx, c.user, key)
			continue
		}
		if prior, settled := c.sc.JDB.PaidSum(ctx, c.user, key); settled {
			if _, err := c.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vjdb.Code, Username: c.user, GameKey: orig.GameKey, OrderKey: key, Currency: r.Currency, Amount: money.ToYuan(prior)}); err != nil && !invalidStatus(err) {
				logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] cancel rollback failed: %v", c.user, key, err)
				c.failed(ctx, orig.RoundID, key, "RollbackOrder failed: "+err.Error())
				return fail(rollbackFail, "rollback failed", 0)
			}
		}
		stake := money.ToYuan(orig.Amount)
		after, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vjdb.Code, Username: c.user, GameKey: orig.GameKey, OrderKey: key, Currency: r.Currency, Refund: stake})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] cancel failed: %v", c.user, key, err)
			c.failed(ctx, orig.RoundID, key, "CancelOrder failed: "+err.Error())
			return fail(stBusy, "cancel failed", 0)
		}
		c.sc.JDB.ClearPaid(ctx, c.user, key)
		c.confirmValid(ctx, orig.GameKey, key, 0) // a cancelled bet has no turnover
		c.save(ctx, orig.GameKey, cancelID, orig.RoundID, "cancel", orders.StatusCancelled, stake, nil, after, after.OrderID)
		last = after.Yuan
	}
	return c.finish(ctx, last)
}

// move credits or debits with no bet to settle against: a stake and a payout in one (an activity credit, a free spin,
// a tip). A failed settle cancels the stake.
func (c *call) move(ctx context.Context, prefix, game string, stake, payout float64) result {
	r := c.r
	key := prefix + strconv.FormatInt(r.TransferID, 10)
	if o, _ := c.f.Orders().ByTransID(ctx, c.user, key); o != nil {
		return ok(money.ToYuan(o.BalanceNew))
	}
	before, ok2 := c.queryBal(ctx)
	if !ok2 {
		return fail(stFail, "balance query failed", 0)
	}
	if stake+payout <= 0 {
		return ok(before.Yuan)
	}
	if lessAmt(before.Yuan, stake) {
		return fail(stNoBalance, "balance not enough", before.Yuan)
	}
	if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vjdb.Code, Username: c.user, GameKey: game, OrderKey: key, RoundNo: key, Currency: r.Currency, Amount: stake}); err != nil {
		logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] bet failed: %v", c.user, key, err)
		c.failed(ctx, key, key, "CreateOrder failed: "+err.Error())
		return fail(stFail, "create failed", before.Yuan)
	}
	after, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vjdb.Code, Username: c.user, GameKey: game, OrderKey: key, Currency: r.Currency, Payout: payout})
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] settle failed: %v", c.user, key, err)
		c.failed(ctx, key, key, "SettleOrder failed: "+err.Error())
		if _, cerr := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vjdb.Code, Username: c.user, GameKey: game, OrderKey: key, Currency: r.Currency, Refund: stake}); cerr != nil {
			logx.WithContext(ctx).Errorf("[cb|jdb|u=%s|k=%s] compensating cancel failed: %v", c.user, key, cerr)
		}
		return fail(stFail, "settle failed", before.Yuan)
	}
	c.confirmValid(ctx, game, key, 0)
	c.save(ctx, game, key, key, "settle", orders.StatusSettled, stake, before, after, after.OrderID)
	return ok(after.Yuan)
}
