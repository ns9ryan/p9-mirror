// Package awc holds the logic behind AWC's wallet callbacks.
//
// AWC posts one form (key=<cert>&message=<json>) to one endpoint and picks the operation with message.action.
// Every answer is HTTP 200: {"status":"0000",...} on success, {"status":"1018"} when a bet cannot be paid,
// {"status":"9999","desc":".."} for everything else. A message carries a batch (txns); each txn is handled on its
// own, and the call succeeds when at least one went through (the actions that answer with a balance) or always
// (the ones that answer with a status only, as the legacy gateway did).
//
// The orders kept for the duplicate check are keyed by the vendor's platformTxId, with a prefix for every
// follow-up action ("cancel_", "settle_", "void_" ...), so a retried call is recognised and a follow-up can find
// what it follows. A cancel that arrives before its bet is parked in Redis and applied when the bet comes.
package awc

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vawc "oa.98ent.com/p9/game-connector/pkg/vendors/awc"

	"github.com/zeromicro/go-zero/core/logx"
)

// AWC status codes.
const (
	statusOK           = "0000"
	statusInsufficient = "1018"
	statusError        = "9999"

	// rollbackCategory is the wallet's category for undoing a completed settlement.
	rollbackCategory = 8
)

type resp struct {
	Status    string   `json:"status"`
	Desc      string   `json:"desc,omitempty"`
	Balance   *float64 `json:"balance,omitempty"`
	BalanceTs *string  `json:"balanceTs,omitempty"`
	UserId    string   `json:"userId,omitempty"` // echoed by getBalance only
}

func errResp(desc string) resp { return resp{Status: statusError, Desc: desc} }

func insufficientResp() resp { return resp{Status: statusInsufficient, Desc: "Insufficient Balance"} }

// noBal is the answer of the actions that return no balance.
func noBal() resp { return resp{Status: statusOK} }

// BadBody is what a request that cannot be read gets.
var BadBody = errResp("invalid message")

// awcTZ is the +08:00 offset AWC expects in balanceTs, whatever the server's own zone is.
var awcTZ = time.FixedZone("+08:00", 8*60*60)

// tsLayout is ISO8601 with milliseconds, e.g. 2026-07-08T11:55:43.141+08:00.
const tsLayout = "2006-01-02T15:04:05.000Z07:00"

// balanceOnly answers with the balance, floored to 3 decimals: rounding up could show a balance above the real
// one, and a player who bets exactly that would be refused.
func balanceOnly(yuan float64) resp {
	b, ts := money.FloorBal(yuan, 3), time.Now().In(awcTZ).Format(tsLayout)
	return resp{Status: statusOK, Balance: &b, BalanceTs: &ts}
}

func balanceUser(yuan float64, userID string) resp {
	r := balanceOnly(yuan)
	r.UserId = userID
	return r
}

// Transfer is the one endpoint: it checks the key and dispatches on message.action.
func Transfer(ctx context.Context, sc *svc.ServiceContext, req *types.AwcReq) any {
	cfg, err := vendorcfg.Load[vawc.Config](ctx, sc.VendorCfg, vawc.Code)
	if err != nil || !vawc.KeyOK(req.Key, cfg.Cert) {
		logx.WithContext(ctx).Errorf("[cb|awc] refused: bad key or no config (%v)", err)
		return errResp("invalid key")
	}
	if req.Message == "" {
		logx.WithContext(ctx).Errorf("[cb|awc] empty message")
		return errResp("empty message")
	}
	var msg vawc.Message
	if err := json.Unmarshal([]byte(req.Message), &msg); err != nil {
		logx.WithContext(ctx).Errorf("[cb|awc] bad message: %v", err)
		return errResp("invalid message")
	}
	h := handler{sc: sc, f: sc.Flow, msg: &msg}
	switch msg.Action {
	case "getBalance":
		return h.getBalance(ctx)
	case "bet":
		return h.bet(ctx)
	case "cancelBet":
		return h.cancelBet(ctx)
	case "adjustBet":
		return h.adjustBet(ctx)
	case "voidBet":
		return h.voidBet(ctx)
	case "unvoidBet":
		return h.unvoidBet(ctx)
	case "settle":
		return h.settle(ctx)
	case "unsettle":
		return h.unsettle(ctx)
	case "voidSettle":
		return h.voidSettle(ctx)
	case "unvoidSettle":
		return h.unvoidSettle(ctx)
	case "betNSettle":
		return h.betNSettle(ctx)
	case "cancelBetNSettle":
		return h.cancelBetNSettle(ctx)
	case "freeSpin":
		return h.freeSpin(ctx)
	case "give":
		return h.give(ctx)
	case "resettle":
		return h.resettle(ctx)
	case "refund":
		return h.refund(ctx)
	case "tip":
		return h.tip(ctx)
	case "cancelTip":
		return h.cancelTip(ctx)
	}
	logx.WithContext(ctx).Errorf("[cb|awc|u=%s] unknown action %q", msg.UserId, msg.Action)
	return errResp("unknown action")
}

type handler struct {
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	msg *vawc.Message
}

func tag(user, key string) string { return "[cb|awc|u=" + user + "|k=" + key + "]" }

// ---- helpers --------------------------------------------------------------------------------------

// distinctUsers lists the players of a batch, first appearance first, by their numeric id (so "7" and "user7"
// are one player and one lock).
func distinctUsers(txns []vawc.Txn) []string {
	seen := map[int64]bool{}
	var out []string
	for _, t := range txns {
		if id := walletflow.ParseUsername(t.UserId); !seen[id] {
			seen[id] = true
			out = append(out, t.UserId)
		}
	}
	return out
}

// locked runs fn holding the wallet lock of every named player. A request that mixes players (AWC's multi-bet
// roulette calls do) must lock all of them: handling the others' txns under the first player's lock leaves their
// wallets unguarded. Locks are taken in the order given; AWC lists a batch's players in a stable order.
func (h handler) locked(ctx context.Context, users []string, fn func(ctx context.Context) any) any {
	var run func(ctx context.Context, i int) any
	run = func(ctx context.Context, i int) any {
		if i == len(users) {
			return fn(ctx)
		}
		var out any
		err := h.f.WithUser(ctx, walletflow.ParseUsername(users[i]), func(ctx context.Context) error {
			out = run(ctx, i+1)
			return nil
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s lock failed: %v", tag(users[i], ""), err)
			return errResp("lock failed")
		}
		return out
	}
	return run(ctx, 0)
}

// lockedFirst is locked for the actions that act for the first txn's player.
func (h handler) lockedFirst(ctx context.Context, fn func(ctx context.Context, user string) any) any {
	user := h.msg.Txns[0].UserId
	return h.locked(ctx, []string{user}, func(ctx context.Context) any { return fn(ctx, user) })
}

// balance is the player's current balance. A non-success answer of the wallet is an error here: a callback must
// not report a made-up balance.
func (h handler) balance(ctx context.Context, user string) (*walletflow.Balance, error) {
	b, err := h.f.BalanceOf(ctx, vawc.Code, user, vawc.FallbackCurrency)
	if err != nil {
		return nil, err
	}
	if b.Code != int32(wallet.Code_SUCCESS) {
		return nil, fmt.Errorf("balance code=%d msg=%s", b.Code, b.Msg)
	}
	return b, nil
}

// snapshot reads a player's recent orders once per request. ByTransID rescans the whole Redis list and, on a
// miss, goes to the database; a 30-txn batch would do that 60 times. Take it after the player lock, so no
// concurrent call can change the list underneath.
type snapshot struct {
	h      handler
	byUser map[string]map[string]*orders.Info
}

func (h handler) snapshot() *snapshot {
	return &snapshot{h: h, byUser: map[string]map[string]*orders.Info{}}
}

func (s *snapshot) user(ctx context.Context, user string) map[string]*orders.Info {
	if m, ok := s.byUser[user]; ok {
		return m
	}
	list, _ := s.h.f.Orders().List(ctx, user) // newest first
	m := make(map[string]*orders.Info, len(list))
	for _, o := range list {
		if o != nil && m[o.TransId] == nil {
			m[o.TransId] = o
		}
	}
	s.byUser[user] = m
	return m
}

// get finds the order for key; a miss in the snapshot falls back to the full lookup (Redis, then the audit
// table), so a retry after the Redis entry expired is still recognised.
func (s *snapshot) get(ctx context.Context, user, key string) *orders.Info {
	if o := s.user(ctx, user)[key]; o != nil {
		return o
	}
	o, _ := s.h.f.Orders().ByTransID(ctx, user, key)
	return o
}

// dedup looks up a derived entry ("settle_"+id). When the base order is in the snapshot the derived entry's
// absence is final (both were written to the same list), so there is no fallback; without the base order it is get.
func (s *snapshot) dedup(ctx context.Context, user, key, baseKey string) *orders.Info {
	m := s.user(ctx, user)
	if o := m[key]; o != nil {
		return o
	}
	if m[baseKey] != nil {
		return nil
	}
	return s.get(ctx, user, key)
}

// txnMsg is the message with only the txn being handled: the audit row is written per txn, and a 30-txn batch
// in every row made each insert slow.
func (h handler) txnMsg(t vawc.Txn) *vawc.Message {
	m := *h.msg
	m.Txns = []vawc.Txn{t}
	return &m
}

// save records a completed operation in the order list and the audit table. The caller sets what is specific to
// the operation; the rest is filled in here.
func (h handler) save(ctx context.Context, user string, t vawc.Txn, o *orders.Info) {
	now := time.Now()
	o.UserID, o.CreateTime, o.UpdateTime = user, now, now
	if o.Currency == "" {
		o.Currency = t.Currency
	}
	o.IntTransId = h.sc.ID.String()
	h.f.Orders().Save(ctx, o, h.txnMsg(t), nil, "")
}

// failed leaves an audit row for a call that did not go through (the order list is not touched, so the call stays
// retryable).
func (h handler) failed(ctx context.Context, user, roundID, extTransID string, t vawc.Txn, reason string) {
	h.f.Orders().Failed(ctx, &orders.Info{IntTransId: h.sc.ID.String(), UserID: user, RoundID: roundID, TransId: extTransID}, h.txnMsg(t), reason)
}

func logID(o *walletflow.Balance) string { return strconv.FormatInt(o.OrderID, 10) }

// ---- getBalance -----------------------------------------------------------------------------------

func (h handler) getBalance(ctx context.Context) any {
	user := h.msg.UserId
	// Under the lock, so a bet, settle or cancel that is running finishes first and the balance is not stale.
	return h.locked(ctx, []string{user}, func(ctx context.Context) any {
		b, err := h.balance(ctx, user)
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|awc|u=%s] getBalance failed: %v", user, err)
			return errResp("balance query failed")
		}
		return balanceUser(b.Yuan, user)
	})
}

// ---- bet / cancelBet ------------------------------------------------------------------------------

func (h handler) bet(ctx context.Context) any {
	txns := h.msg.Txns
	if len(txns) == 0 {
		return errResp("missing txns")
	}
	return h.locked(ctx, distinctUsers(txns), func(ctx context.Context) any {
		p := h.snapshot()
		known := make([]*orders.Info, len(txns))
		newTotal := map[string]float64{}
		for i, t := range txns {
			if known[i] = p.get(ctx, t.UserId, t.PlatformTxId); known[i] == nil {
				newTotal[t.UserId] += t.BetAmount
			}
		}
		// A multi-bet batch is all or nothing: if a player's new bets together exceed their balance the whole call
		// is refused with 1018 before any order exists. Checking txn by txn would take a prefix of the batch and
		// still answer 0000.
		running := map[string]float64{}
		for _, user := range distinctUsers(txns) {
			total, ok := newTotal[user]
			if !ok {
				continue
			}
			b, err := h.balance(ctx, user)
			if err != nil {
				logx.WithContext(ctx).Errorf("%s bet: balance failed: %v", tag(user, ""), err)
				return errResp("balance query failed")
			}
			if total > b.Yuan {
				logx.WithContext(ctx).Errorf("%s bet: insufficient balance for the batch total=%v balance=%v", tag(user, ""), total, b.Yuan)
				return insufficientResp()
			}
			running[user] = b.Yuan
		}

		var balance float64
		found, insufficient := false, false
		for i, t := range txns {
			user, id := t.UserId, t.PlatformTxId
			if c := known[i]; c != nil {
				balance, found = money.ToYuan(c.BalanceNew), true
				continue
			}
			prev := running[user]
			if t.BetAmount > prev {
				logx.WithContext(ctx).Errorf("%s bet: insufficient balance bet=%v balance=%v", tag(user, id), t.BetAmount, prev)
				insufficient = true
				continue
			}
			after, err := h.f.Bet(ctx, walletflow.BetIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id,
				RoundNo: t.RoundId, Currency: t.Currency, Amount: t.BetAmount})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s bet failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, id, t, "CreateOrder failed: "+err.Error())
				insufficient = insufficient || walletflow.IsInsufficientBalance(err)
				continue
			}
			bet := &orders.Info{TransId: id, OrderID: id, RoundID: t.RoundId, Amount: money.ToMinor(t.BetAmount), TransType: "bet", GameKey: t.GameCode,
				Balance: money.ToMinor(prev), BalanceNew: after.Minor, Status: orders.StatusOpen, WalletLogId: logID(after)}
			h.save(ctx, user, t, bet)
			balance, found, running[user] = after.Yuan, true, after.Yuan

			// The cancel may have come first (AWC retries out of order): undo the order we just made.
			if h.sc.AWC.PopPendingCancel(ctx, "bet", user, id) {
				if c, err := h.cancelOrder(ctx, user, t, bet, "cancel_", "cancel"); err != nil {
					logx.WithContext(ctx).Errorf("%s bet: applying the earlier cancelBet failed: %v", tag(user, id), err)
				} else {
					balance, running[user] = c.Yuan, c.Yuan
				}
			}
		}
		if !found {
			if insufficient {
				return insufficientResp()
			}
			return errResp("bet failed")
		}
		return balanceOnly(balance)
	})
}

// cancelOrder gives an order's stake back and records the cancel under prefix+id. It serves cancelBet (prefix
// "cancel_") and cancelTip ("canceltip_"), and a bet or tip that finds its cancel already waiting.
func (h handler) cancelOrder(ctx context.Context, user string, t vawc.Txn, orig *orders.Info, prefix, transType string) (*walletflow.Balance, error) {
	id := t.PlatformTxId
	b, err := h.f.Cancel(ctx, walletflow.CancelIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id,
		Currency: orig.Currency, Refund: money.ToYuan(orig.Amount)})
	if err != nil {
		return nil, fmt.Errorf("CancelOrder failed: %w", err)
	}
	h.save(ctx, user, t, &orders.Info{TransId: prefix + id, OrderID: id, RoundID: t.RoundId, Amount: orig.Amount, Currency: orig.Currency,
		TransType: transType, GameKey: t.GameCode, BalanceNew: b.Minor, Status: orders.StatusCancelled, LastIntTransId: orig.IntTransId, WalletLogId: logID(b)})
	return b, nil
}

func (h handler) cancelBet(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return errResp("missing txns")
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		var balance float64
		found := false
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			if c := p.dedup(ctx, user, "cancel_"+id, id); c != nil {
				balance, found = money.ToYuan(c.BalanceNew), true
				continue
			}
			orig := p.get(ctx, user, id)
			if orig == nil {
				// The bet has not arrived: remember the cancel, the bet undoes itself when it does.
				if err := h.sc.AWC.MarkPendingCancel(ctx, "bet", user, id); err != nil {
					logx.WithContext(ctx).Errorf("%s cancelBet: parking the cancel failed: %v", tag(user, id), err)
				}
				continue
			}
			b, err := h.cancelOrder(ctx, user, t, orig, "cancel_", "cancel")
			if err != nil {
				logx.WithContext(ctx).Errorf("%s cancelBet: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, id, t, err.Error())
				continue
			}
			balance, found = b.Yuan, true
		}
		if !found {
			if b, err := h.balance(ctx, user); err == nil {
				return balanceOnly(b.Yuan)
			}
			return errResp("cancel failed")
		}
		return balanceOnly(balance)
	})
}

// ---- adjustBet / voidBet / unvoidBet --------------------------------------------------------------

// adjustBet is sent when the odds are negative: the part of the bet that was charged too much goes back.
//
// ponytail: ported as the legacy gateway had it. The duplicate check is the bare platformTxId, which is also the
// bet's own key, so once the bet is known this answers with the bet's balance and moves nothing. Only an
// adjustBet for a bet we never saw reaches the wallet, as a settle of adjustAmount. If AWC's adjustBet must
// really refund, key the check on "adjust_"+id and decide what the wallet should do for it (a settle would close
// the bet), then test it against AWC's sandbox.
func (h handler) adjustBet(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return errResp("missing txns")
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		var balance float64
		found := false
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			if c := p.get(ctx, user, id); c != nil {
				balance, found = money.ToYuan(c.BalanceNew), true
				continue
			}
			before, err := h.balance(ctx, user)
			if err != nil {
				logx.WithContext(ctx).Errorf("%s adjustBet: balance failed: %v", tag(user, id), err)
				continue
			}
			after, err := h.f.Settle(ctx, walletflow.SettleIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id, Currency: t.Currency, Payout: t.AdjustAmount})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s adjustBet failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, id, t, "SettleOrder failed: "+err.Error())
				continue
			}
			h.save(ctx, user, t, &orders.Info{TransId: id, OrderID: id, RoundID: t.RoundId, Amount: money.ToMinor(t.AdjustAmount), TransType: "adjust", GameKey: t.GameCode,
				Balance: before.Minor, BalanceNew: after.Minor, Status: orders.StatusSettled, WalletLogId: logID(after)})
			balance, found = after.Yuan, true
		}
		if !found {
			return errResp("adjustBet failed")
		}
		return balanceOnly(balance)
	})
}

// voidBet refunds the bet (BET to VOID). It answers 0000 with no balance even when a txn failed, as the legacy
// gateway did: the failure is in the log and the audit table, and AWC does not retry.
func (h handler) voidBet(ctx context.Context) any {
	txns := h.msg.Txns
	if len(txns) == 0 {
		return noBal()
	}
	return h.locked(ctx, distinctUsers(txns), func(ctx context.Context) any {
		p := h.snapshot()
		for _, t := range txns {
			user, id := t.UserId, t.PlatformTxId
			if p.dedup(ctx, user, "void_"+id, id) != nil {
				continue
			}
			stake, ccy, lastInt := t.BetAmount, t.Currency, ""
			if o := p.get(ctx, user, id); o != nil {
				stake, ccy, lastInt = money.ToYuan(o.Amount), o.Currency, o.IntTransId
			}
			b, err := h.f.Cancel(ctx, walletflow.CancelIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id, Currency: ccy, Refund: stake})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s voidBet failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, id, t, "CancelOrder failed: "+err.Error())
				continue
			}
			h.save(ctx, user, t, &orders.Info{TransId: "void_" + id, OrderID: id, RoundID: t.RoundId, Amount: money.ToMinor(stake), Currency: ccy, TransType: "void",
				GameKey: t.GameCode, BalanceNew: b.Minor, Status: orders.StatusCancelled, LastIntTransId: lastInt, WalletLogId: logID(b)})
		}
		return noBal()
	})
}

// unvoidBet re-opens a voided bet (VOID to BET). voidBet already refunded the stake, so no money moves here: the
// wallet only flips the order's status (a rollback of 0).
func (h handler) unvoidBet(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return noBal()
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		for _, t := range h.msg.Txns {
			id := "unvoid_" + t.PlatformTxId
			if p.dedup(ctx, user, id, "void_"+t.PlatformTxId) != nil {
				continue
			}
			b, err := h.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: t.PlatformTxId,
				Currency: t.Currency, Category: rollbackCategory})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s unvoidBet failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, id, t, "RollbackOrder failed: "+err.Error())
				continue
			}
			h.save(ctx, user, t, &orders.Info{TransId: id, OrderID: t.PlatformTxId, RoundID: t.RoundId, TransType: "unvoid_bet", GameKey: t.GameCode,
				BalanceNew: b.Minor, Status: orders.StatusOpen, WalletLogId: logID(b)})
		}
		return noBal()
	})
}

// ---- tip / cancelTip ------------------------------------------------------------------------------

// tip takes the tip off the player's balance, as an order of its own.
func (h handler) tip(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return errResp("missing txns")
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		var balance float64
		found, insufficient := false, false
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			if c := p.get(ctx, user, id); c != nil {
				balance, found = money.ToYuan(c.BalanceNew), true
				continue
			}
			before, err := h.balance(ctx, user)
			if err != nil {
				logx.WithContext(ctx).Errorf("%s tip: balance failed: %v", tag(user, id), err)
				continue
			}
			after, err := h.f.Bet(ctx, walletflow.BetIn{VenCode: vawc.Code, Username: user, GameKey: t.GameKey(), OrderKey: id,
				RoundNo: t.RoundId, Currency: t.Currency, Amount: t.Tip})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s tip failed: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, id, t, "CreateOrder failed: "+err.Error())
				insufficient = insufficient || walletflow.IsInsufficientBalance(err)
				continue
			}
			tip := &orders.Info{TransId: id, OrderID: id, RoundID: t.RoundId, Amount: money.ToMinor(t.Tip), TransType: "tip", GameKey: t.GameCode,
				Balance: before.Minor, BalanceNew: after.Minor, Status: orders.StatusOpen, WalletLogId: logID(after)}
			h.save(ctx, user, t, tip)
			balance, found = after.Yuan, true

			// cancelTip may have come first: undo the tip we just took.
			if h.sc.AWC.PopPendingCancel(ctx, "tip", user, id) {
				if c, err := h.cancelOrder(ctx, user, t, tip, "canceltip_", "cancel_tip"); err != nil {
					logx.WithContext(ctx).Errorf("%s tip: applying the earlier cancelTip failed: %v", tag(user, id), err)
				} else {
					balance = c.Yuan
				}
			}
		}
		if !found {
			if insufficient {
				return insufficientResp()
			}
			return errResp("tip failed")
		}
		return balanceOnly(balance)
	})
}

func (h handler) cancelTip(ctx context.Context) any {
	if len(h.msg.Txns) == 0 {
		return errResp("missing txns")
	}
	return h.lockedFirst(ctx, func(ctx context.Context, user string) any {
		p := h.snapshot()
		var balance float64
		found := false
		for _, t := range h.msg.Txns {
			id := t.PlatformTxId
			if c := p.dedup(ctx, user, "canceltip_"+id, id); c != nil {
				balance, found = money.ToYuan(c.BalanceNew), true
				continue
			}
			orig := p.get(ctx, user, id)
			if orig == nil {
				// The tip has not arrived: remember the cancel, and answer with the balance as it is (nothing
				// to cancel yet, so the call is not a failure).
				if err := h.sc.AWC.MarkPendingCancel(ctx, "tip", user, id); err != nil {
					logx.WithContext(ctx).Errorf("%s cancelTip: parking the cancel failed: %v", tag(user, id), err)
				}
				if b, err := h.balance(ctx, user); err == nil {
					balance, found = b.Yuan, true
				}
				continue
			}
			b, err := h.cancelOrder(ctx, user, t, orig, "canceltip_", "cancel_tip")
			if err != nil {
				logx.WithContext(ctx).Errorf("%s cancelTip: %v", tag(user, id), err)
				h.failed(ctx, user, t.RoundId, "canceltip_"+id, t, err.Error())
				continue
			}
			balance, found = b.Yuan, true
		}
		if !found {
			return errResp("cancelTip failed")
		}
		return balanceOnly(balance)
	})
}
