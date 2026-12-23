// Package im holds the logic behind IM's Operator Wallet Model callbacks: IM calls these to read the balance, place, settle and refund
// bets, record free-round activity, freeze withdrawals and pre-approve bets. The caller is trusted by IP allowlist; amounts are yuan with
// up to 4 decimals. PlaceBet is all-or-nothing; SettleBet and Refund process each item on its own (IM retries the failed ones).
//
// Every answer is HTTP 200 JSON with an integer Code (0 ok, 504 no player, 510 insufficient amount, 512 insufficient fund, 531 bad
// token, 545 transaction not found, 612 bad request, 999 system failure). The wallet orders are keyed by BetId (stable across a bet's
// life), or by the PlaceBet TransactionId when the product sends no BetId. Settlements and voids leave "settle_", "void_" and "rb_"
// marker records in the player's order list, which is how a retry is recognised.
package im

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vim "oa.98ent.com/p9/game-connector/pkg/vendors/im"

	"github.com/zeromicro/go-zero/core/logx"
)

const venCode = vim.Code

// Input is a callback as the handler read it.
type Input struct {
	Body     []byte
	Header   http.Header
	Method   string
	Path     string
	RawQuery string
}

// BadBody is what a body that cannot be read gets.
func BadBody() any { return ackRsp{Code: codeSystemFail, Message: "read body failed"} }

func bal4(v float64) string { return fmt.Sprintf("%.4f", v) }

// parseTS reads IM's "yyyy-MM-dd HH:mm:ss +08:00" timestamps; anything unparsable becomes now, not a rejected callback.
func parseTS(s string) time.Time {
	s = strings.TrimSpace(s)
	if s != "" {
		for _, layout := range []string{"2006-01-02 15:04:05 -07:00", "2006-01-02 15:04:05 Z07:00", time.RFC3339} {
			if t, err := time.Parse(layout, s); err == nil {
				return t
			}
		}
	}
	return time.Now()
}

// loginName strips the IM player-id prefix (if one is configured) back to the account name the wallet knows.
func loginName(c vim.Config, playerID string) string {
	if c.Prefix != "" {
		return strings.TrimPrefix(playerID, c.Prefix)
	}
	return playerID
}

func ords(sc *svc.ServiceContext) walletflow.Orders { return sc.Flow.Orders() }

// gate loads the settings and checks the caller's IP. On failure it returns the answer to give, built by deny.
func gate(ctx context.Context, sc *svc.ServiceContext, deny func(code int, msg string) any) (vim.Config, any) {
	cfg, err := sc.IM.Config(ctx)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|im] no config: %v", err)
		return cfg, deny(codeSystemFail, "ip not allowed")
	}
	if !cfg.IPAllowed(middleware.IPFrom(ctx)) {
		return cfg, deny(codeSystemFail, "ip not allowed")
	}
	return cfg, nil
}

func batchDeny(code int, msg string) any   { return batchRsp{Code: code, Message: msg} }
func balanceDeny(code int, msg string) any { return balanceRsp{Code: code, Message: msg} }
func ackDeny(code int, msg string) any     { return ackRsp{Code: code, Message: msg} }
func freeDeny(code int, msg string) any {
	return freeRoundResultsRsp{Results: []ackRsp{{Code: code, Message: msg}}}
}

// freeRoundResultsRsp is the shape the free-round calls expect: {"Results":[{"Code":0,...}]}.
type freeRoundResultsRsp struct {
	Results []ackRsp `json:"Results"`
}

func (e env) curBal(ctx context.Context, ln string) float64 {
	if b, err := e.sc.Flow.BalanceOf(ctx, venCode, ln, ""); err == nil && b != nil {
		return b.Yuan
	}
	return 0
}

type env struct {
	sc  *svc.ServiceContext
	cfg vim.Config
}

// marker looks up a settle_, void_ or rb_ record in the player's order list (Redis only, as the legacy lookup was).
func (e env) marker(ctx context.Context, ln, key string) *orders.Info {
	all, err := ords(e.sc).List(ctx, ln)
	if err != nil {
		return nil
	}
	for _, o := range all {
		if o != nil && o.TransId == key {
			return o
		}
	}
	return nil
}

// betsUnderRound is every bet record sharing roundID, for TransactionType "Cancel".
func (e env) betsUnderRound(ctx context.Context, ln, roundID string) []*orders.Info {
	all, err := ords(e.sc).List(ctx, ln)
	if err != nil {
		return nil
	}
	var out []*orders.Info
	for _, o := range all {
		if o != nil && o.RoundID == roundID && o.TransType == "bet" {
			out = append(out, o)
		}
	}
	return out
}

// walletKey is the wallet order key of a bet: BetId, stable across the bet's life (PlaceBet, every settle action, cancel), or the
// PlaceBet TransactionId when the product sends no BetId (IM Slot). It is what saveBet stores as the record's OrderID.
func walletKey(betID, txnID string) string {
	if betID != "" {
		return betID
	}
	return txnID
}

func (e env) saveBet(ctx context.Context, ln string, txn placeBetTxn, order *walletflow.Balance, preBalMinor int64, req any, enqueueForSweep bool) {
	// OrderID carries BetId, so SettleBet can correlate an ESports SettleCashOut (which has no RefTransactionId) back to this bet. TransId
	// stays the PlaceBet TransactionId.
	ords(e.sc).Save(ctx, &orders.Info{
		TransId: txn.TransactionId, OrderID: walletKey(txn.BetId, txn.TransactionId), UserID: ln, RoundID: txn.roundKey(),
		GameID: txn.GameId, GameKey: txn.GameId, Amount: money.ToMinor(txn.Amount), TransType: "bet",
		Balance: preBalMinor, BalanceNew: order.Minor, IntTransId: e.sc.ID.String(),
		WalletLogId: strconv.FormatInt(order.OrderID, 10), Status: 1, CreateTime: time.Now(), Currency: txn.Currency,
	}, req, nil, "")
	// ESports bets go on the sweeper's pending queue: the only product Report/GetBetLog reconciliation covers (ProductWallet 401).
	// They leave it on SettleBet or Refund.
	if enqueueForSweep && txn.BetId != "" {
		if err := e.sc.IMQueue.Enqueue(ctx, ln, txn.BetId); err != nil {
			logx.WithContext(ctx).Infof("[cb|im|u=%s|k=%s] queueing the bet failed (ignored): %v", ln, txn.BetId, err)
		}
	}
}

func (e env) dequeue(ctx context.Context, ln, betID string) {
	if betID == "" {
		return
	}
	if err := e.sc.IMQueue.Dequeue(ctx, ln, betID); err != nil {
		logx.WithContext(ctx).Infof("[cb|im|u=%s|k=%s] dequeue failed (ignored): %v", ln, betID, err)
	}
}

func (e env) saveMarker(ctx context.Context, ln, prefix, betKey, wKey, gameKey, roundID string, amount float64, newBalMinor int64, status int, walletLogID string, req any) {
	ords(e.sc).Save(ctx, &orders.Info{
		TransId: prefix + betKey, OrderID: prefix + betKey, UserID: ln, RoundID: roundID, ShoeID: wKey,
		GameID: gameKey, GameKey: gameKey, Amount: money.ToMinor(amount), TransType: strings.TrimSuffix(prefix, "_"),
		BalanceNew: newBalMinor, IntTransId: e.sc.ID.String(), WalletLogId: walletLogID, Status: status, CreateTime: time.Now(),
	}, req, nil, "")
}

// withUsers runs fn holding the wallet lock of every distinct player (in the order they appear), the way a multi-player SettleBet or
// Refund holds them for the whole request.
func (e env) withUsers(ctx context.Context, players []string, fn func(ctx context.Context)) error {
	seen := map[string]bool{}
	var distinct []string
	for _, p := range players {
		if !seen[p] {
			seen[p] = true
			distinct = append(distinct, p)
		}
	}
	var run func(ctx context.Context, i int) error
	run = func(ctx context.Context, i int) error {
		if i == len(distinct) {
			fn(ctx)
			return nil
		}
		return e.sc.Flow.WithUser(ctx, walletflow.ParseUsername(distinct[i]), func(ctx context.Context) error { return run(ctx, i+1) })
	}
	return run(ctx, 0)
}

// ---- GetBalance -----------------------------------------------------------------------------------

func GetBalance(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	cfg, denied := gate(ctx, sc, balanceDeny)
	if denied != nil {
		return denied
	}
	var req getBalanceReq
	if err := json.Unmarshal(in.Body, &req); err != nil {
		return balanceRsp{Code: codeInvalidArg, Message: "invalid request"}
	}
	if req.PlayerId == "" {
		return balanceRsp{Code: codePlayerNoExst, Message: "Player does not exist."}
	}
	b, err := sc.Flow.BalanceOf(ctx, venCode, loginName(cfg, req.PlayerId), "")
	if err != nil || b == nil {
		logx.WithContext(ctx).Errorf("[cb|im|u=%s] GetBalance failed: %v", req.PlayerId, err)
		return balanceRsp{Code: codePlayerNoExst, Message: "Player does not exist."}
	}
	return balanceRsp{Code: codeOK, Message: "Successful.", PlayerID: req.PlayerId, Currency: req.Currency, Balance: bal4(b.Yuan)}
}

// ---- PlaceBet -------------------------------------------------------------------------------------

// PlaceBet books all the bets of the request for one player, or none: when one fails, those already created are cancelled again. The
// legacy gateway created them in one atomic batch call first and fell back to this path when the batch failed.
func PlaceBet(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	cfg, denied := gate(ctx, sc, batchDeny)
	if denied != nil {
		return denied
	}
	e := env{sc, cfg}
	var req placeBetReq
	if err := json.Unmarshal(in.Body, &req); err != nil || len(req.Transactions) == 0 {
		return batchRsp{Code: codeInvalidArg, Message: "invalid request"}
	}
	player := req.Transactions[0].PlayerId
	ln := loginName(cfg, player)

	// Session-token check: reject when a token was stored for this player and game at launch and it does not match. When none is stored
	// (a Redis eviction, or a launch from before this check) the bet is allowed and logged.
	stored := sc.IMState.Session(ctx, player, req.Transactions[0].GameId)
	if stored == "" {
		stored = sc.IMState.Session(ctx, player, "-") // the player-scoped fallback
	}
	switch {
	case stored != "" && stored != req.SessionToken:
		return batchRsp{Code: codeInvalidToken, Message: "Invalid Token"}
	case stored == "":
		logx.WithContext(ctx).Infof("[cb|im|u=%s|k=%s] PlaceBet with no stored session token, allowed", player, req.Transactions[0].GameId)
	}

	var out any
	if err := e.withUsers(ctx, []string{ln}, func(ctx context.Context) { out = e.placeBet(ctx, ln, player, req) }); err != nil {
		return batchRsp{Code: codeSystemFail, Message: "lock failed"}
	}
	return out
}

func (e env) placeBet(ctx context.Context, ln, player string, req placeBetReq) any {
	preBal := e.curBal(ctx, ln)
	results := make([]itemRsp, len(req.Transactions))
	toCreate := make([]placeBetTxn, 0, len(req.Transactions))
	slot := make(map[string]int, len(req.Transactions)) // TransactionId to its index in results

	for i, txn := range req.Transactions {
		if existing, _ := ords(e.sc).ByTransID(ctx, ln, txn.TransactionId); existing != nil {
			results[i] = itemRsp{Code: codeOK, Message: "Successful.", TransactionId: txn.TransactionId, Balance: money.ToYuan(existing.BalanceNew)}
			continue
		}
		slot[txn.TransactionId] = i
		toCreate = append(toCreate, txn)
	}
	if len(toCreate) == 0 { // every item a replay
		return batchRsp{Code: codeOK, Message: "Successful.", Results: results}
	}
	esports := strings.Contains(strings.ToUpper(req.ProductWallet), "ESPORT")

	created := make([]placeBetTxn, 0, len(toCreate))
	preMinor := money.ToMinor(preBal)
	for _, txn := range toCreate {
		order, err := e.sc.Flow.Bet(ctx, walletflow.BetIn{VenCode: venCode, Username: ln, GameKey: txn.GameId, OrderKey: walletKey(txn.BetId, txn.TransactionId),
			RoundNo: txn.roundKey(), Currency: txn.Currency, Amount: txn.Amount, At: parseTS(txn.TimeStamp)})
		if err != nil || order == nil {
			logx.WithContext(ctx).Errorf("[cb|im|u=%s|k=%s] PlaceBet CreateOrder failed: %v", player, txn.TransactionId, err)
			e.compensate(ctx, ln, created)
			// A failed create is overwhelmingly insufficient balance; 510 is the code IM acts on. Other causes (game not found) show in the
			// log line above.
			return batchRsp{Code: codeInsufficient, Message: "Insufficient amount."}
		}
		txn := txn
		e.saveBet(ctx, ln, txn, order, preMinor, &txn, esports)
		preMinor = order.Minor
		created = append(created, txn)
		results[slot[txn.TransactionId]] = itemRsp{Code: codeOK, Message: "Successful.", TransactionId: txn.TransactionId, Balance: order.Yuan}
	}
	return batchRsp{Code: codeOK, Message: "Successful.", Results: results}
}

// compensate best-effort cancels the bets already created before a later item of the same all-or-nothing PlaceBet failed. If a cancel
// fails here, the refund that SettleBet triggers is IM's backstop.
func (e env) compensate(ctx context.Context, ln string, created []placeBetTxn) {
	for _, txn := range created {
		if _, err := e.sc.Flow.Cancel(ctx, walletflow.CancelIn{VenCode: venCode, Username: ln, GameKey: txn.GameId, OrderKey: walletKey(txn.BetId, txn.TransactionId), Refund: txn.Amount}); err != nil {
			logx.WithContext(ctx).Errorf("[cb|im|u=%s|k=%s] PlaceBet compensation cancel failed: %v", ln, txn.TransactionId, err)
			continue
		}
		_ = e.sc.Orders.RemoveByOrderID(ctx, ln, txn.TransactionId)
	}
}

// ---- SettleBet ------------------------------------------------------------------------------------

type settleWork struct {
	pos      int
	ln       string
	txn      settleBetTxn
	betOrder *orders.Info
	gameKey  string
	stake    float64
	gross    float64
}

func SettleBet(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	cfg, denied := gate(ctx, sc, batchDeny)
	if denied != nil {
		return denied
	}
	e := env{sc, cfg}
	var req settleBetReq
	if err := json.Unmarshal(in.Body, &req); err != nil || len(req.Transactions) == 0 {
		return batchRsp{Code: codeInvalidArg, Message: "invalid request"}
	}
	// SettleBet is multi-player: every distinct player's lock is held for the whole request.
	players := make([]string, len(req.Transactions))
	for i, t := range req.Transactions {
		players[i] = loginName(cfg, t.PlayerId)
	}
	results := make([]itemRsp, len(req.Transactions))
	err := e.withUsers(ctx, players, func(ctx context.Context) {
		for i := range req.Transactions {
			txn := req.Transactions[i]
			ln := players[i]
			if m := e.marker(ctx, ln, "settle_"+txn.TransactionId); m != nil { // an idempotent replay
				results[i] = itemRsp{Code: codeOK, Message: "Successful.", TransactionId: txn.TransactionId, Balance: money.ToYuan(m.BalanceNew)}
				continue
			}
			betOrder, gameKey, found := e.resolveSettleBet(ctx, ln, txn)
			if !found {
				results[i] = itemRsp{Code: codeRefNotFound, Message: "TransactionId is not found at Operator side.", TransactionId: txn.TransactionId, Balance: e.curBal(ctx, ln)}
				continue
			}
			// the gross is credited verbatim
			results[i] = e.settleOne(ctx, &settleWork{pos: i, ln: ln, txn: txn, betOrder: betOrder, gameKey: gameKey, stake: money.ToYuan(betOrder.Amount), gross: txn.Amount})
		}
	})
	if err != nil {
		return batchRsp{Code: codeSystemFail, Message: "lock failed"}
	}
	return batchRsp{Code: codeOK, Message: "Success", Results: results}
}

// resolveSettleBet finds the placed bet a settle item refers to: RefTransactionId first (LD, Slot, Lottery, Racing), then BetId (an
// ESports SettleCashOut carries no RefTransactionId).
func (e env) resolveSettleBet(ctx context.Context, ln string, txn settleBetTxn) (betOrder *orders.Info, gameKey string, found bool) {
	refs := txn.refs()
	ref := txn.TransactionId
	if len(refs) > 0 {
		ref = refs[0]
	}
	if len(refs) > 1 {
		// A settlement covering several placed bets: the first ref is settled for the full Amount. Split it per ref if a product ever
		// relies on that.
		logx.WithContext(ctx).Infof("[cb|im|u=%s|k=%s] SettleBet has %d refs; settling first only", txn.PlayerId, txn.TransactionId, len(refs))
	}
	betOrder, _ = ords(e.sc).ByTransID(ctx, ln, ref)
	if betOrder == nil && txn.BetId != "" {
		betOrder, _ = ords(e.sc).LastByOrderID(ctx, ln, txn.BetId) // PlaceBet stored BetId as the OrderID
	}
	if betOrder == nil {
		return nil, "", false
	}
	gameKey = betOrder.GameKey
	if gameKey == "" {
		gameKey = txn.GameId
	}
	return betOrder, gameKey, true
}

// settleOne settles one item (the caller holds the player's lock). The wallet credits the amount as it is, and a 0 (a losing bet)
// leaves the stake lost. The valid bet is the stake: IM has no turnover field.
func (e env) settleOne(ctx context.Context, w *settleWork) itemRsp {
	settled, err := e.sc.Flow.Settle(ctx, walletflow.SettleIn{VenCode: venCode, Username: w.ln, GameKey: w.gameKey, OrderKey: w.betOrder.OrderID, Payout: w.gross, Valid: w.stake, UpdateValid: true})
	if err != nil || settled == nil {
		logx.WithContext(ctx).Errorf("[cb|im|u=%s|k=%s] SettleBet SettleOrder failed: %v", w.txn.PlayerId, w.txn.TransactionId, err)
		return itemRsp{Code: codeSystemFail, Message: "System has failed to process your request.", TransactionId: w.txn.TransactionId, Balance: e.curBal(ctx, w.ln)}
	}
	e.saveMarker(ctx, w.ln, "settle_", w.txn.TransactionId, w.betOrder.OrderID, w.gameKey, w.betOrder.RoundID, w.gross, settled.Minor, 3, strconv.FormatInt(settled.OrderID, 10), &w.txn)
	e.dequeue(ctx, w.ln, w.txn.BetId)
	return itemRsp{Code: codeOK, Message: "Successful.", TransactionId: w.txn.TransactionId, Balance: settled.Yuan}
}

// ---- Refund ---------------------------------------------------------------------------------------

func Refund(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	cfg, denied := gate(ctx, sc, batchDeny)
	if denied != nil {
		return denied
	}
	e := env{sc, cfg}
	var req refundReq
	if err := json.Unmarshal(in.Body, &req); err != nil || len(req.Transactions) == 0 {
		return batchRsp{Code: codeInvalidArg, Message: "invalid request"}
	}
	// Refund is multi-player: every distinct player's lock is held for the whole request.
	players := make([]string, len(req.Transactions))
	for i, t := range req.Transactions {
		players[i] = loginName(cfg, t.PlayerId)
	}
	results := make([]itemRsp, len(req.Transactions))
	err := e.withUsers(ctx, players, func(ctx context.Context) {
		for i := range req.Transactions {
			results[i] = e.refundOne(ctx, players[i], req.Transactions[i])
		}
	})
	if err != nil {
		return batchRsp{Code: codeSystemFail, Message: "lock failed"}
	}
	return batchRsp{Code: codeOK, Message: "Success", Results: results}
}

// refundOne handles one refund item; the caller holds the player's lock.
func (e env) refundOne(ctx context.Context, ln string, txn refundTxn) itemRsp {
	ok := func(bal float64) itemRsp {
		return itemRsp{Code: codeOK, Message: "Successful.", TransactionId: txn.TransactionId, Balance: bal}
	}
	fail := func(code int, msg string) itemRsp {
		return itemRsp{Code: code, Message: msg, TransactionId: txn.TransactionId, Balance: e.curBal(ctx, ln)}
	}

	// CancelFRB carries no fund movement: acknowledged.
	if txn.TransactionType == "CancelFRB" {
		return ok(e.curBal(ctx, ln))
	}

	switch txn.TransactionType {
	case "CancelSettlement":
		m := e.marker(ctx, ln, "settle_"+txn.RefTransactionId)
		if m == nil {
			return fail(codeRefNotFound, "TransactionId is not found at Operator side.")
		}
		amt := money.ToYuan(m.Amount)
		rbKey := m.ShoeID // the wallet order key stashed on the settle marker
		if rbKey == "" {
			rbKey = txn.RefTransactionId
		}
		rolled, err := e.sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: venCode, Username: ln, GameKey: m.GameKey, OrderKey: rbKey, Category: 8, Amount: amt})
		if err != nil || rolled == nil {
			logx.WithContext(ctx).Errorf("[cb|im|u=%s|k=%s] Refund CancelSettlement rollback failed: %v", txn.PlayerId, txn.TransactionId, err)
			return fail(codeSystemFail, "System has failed to process your request.")
		}
		_ = e.sc.Orders.RemoveByOrderID(ctx, ln, "settle_"+txn.RefTransactionId)
		e.saveMarker(ctx, ln, "rb_", txn.RefTransactionId, rbKey, m.GameKey, m.RoundID, amt, rolled.Minor, 1, strconv.FormatInt(rolled.OrderID, 10), &txn)
		return ok(rolled.Yuan)

	case "Cancel":
		// A whole-round cancel (IM Slot): RefTransactionId is the RoundId.
		bets := e.betsUnderRound(ctx, ln, txn.RefTransactionId)
		if len(bets) == 0 {
			return fail(codeRefNotFound, "TransactionId is not found at Operator side.")
		}
		last := e.curBal(ctx, ln)
		for _, b := range bets {
			if e.marker(ctx, ln, "void_"+b.TransId) != nil {
				continue
			}
			last = e.cancelBet(ctx, ln, b, &txn, last)
		}
		return ok(last)

	default:
		// CancelWager, CancelTips, CancelProviderTourFee, CancelProviderBonus, CancelCommission
		betOrder, _ := ords(e.sc).ByTransID(ctx, ln, txn.RefTransactionId)
		if betOrder == nil {
			return fail(codeRefNotFound, "TransactionId is not found at Operator side.")
		}
		if e.marker(ctx, ln, "void_"+betOrder.TransId) != nil {
			return ok(e.curBal(ctx, ln)) // an idempotent replay
		}
		return ok(e.cancelBet(ctx, ln, betOrder, &txn, e.curBal(ctx, ln)))
	}
}

// cancelBet rolls a settle back (if there is one), then voids the stake of one bet, leaving a void_ marker. It returns the balance
// after the cancel, or fallback when the cancel failed.
func (e env) cancelBet(ctx context.Context, ln string, betOrder *orders.Info, req any, fallback float64) float64 {
	mkey := betOrder.TransId // the marker key
	wkey := betOrder.OrderID // the wallet order key (BetId)
	last := fallback
	if s := e.marker(ctx, ln, "settle_"+mkey); s != nil {
		rolled, err := e.sc.Flow.Rollback(ctx, walletflow.RollbackIn{VenCode: venCode, Username: ln, GameKey: betOrder.GameKey, OrderKey: wkey, Category: 8, Amount: money.ToYuan(s.Amount)})
		if err == nil && rolled != nil {
			last = rolled.Yuan
			_ = e.sc.Orders.RemoveByOrderID(ctx, ln, "settle_"+mkey)
		} else {
			logx.WithContext(ctx).Errorf("[cb|im|u=%s|k=%s] Refund rollback-before-void failed: %v", ln, wkey, err)
		}
	}
	stake := money.ToYuan(betOrder.Amount)
	cancelled, err := e.sc.Flow.Cancel(ctx, walletflow.CancelIn{VenCode: venCode, Username: ln, GameKey: betOrder.GameKey, OrderKey: wkey, Refund: stake})
	if err != nil || cancelled == nil {
		logx.WithContext(ctx).Errorf("[cb|im|u=%s|k=%s] Refund CancelOrder failed: %v", ln, wkey, err)
		return last
	}
	e.saveMarker(ctx, ln, "void_", mkey, wkey, betOrder.GameKey, betOrder.RoundID, stake, cancelled.Minor, 2, strconv.FormatInt(cancelled.OrderID, 10), req)
	e.dequeue(ctx, ln, betOrder.OrderID)
	return cancelled.Yuan
}

// ---- free round, freeze withdrawal, get approval --------------------------------------------------

// freeRoundAck: no funds move in the operator wallet model, the free-round bundle settles later through SettleBet. The call is logged
// for audit and acknowledged.
func freeRoundAck(ctx context.Context, sc *svc.ServiceContext, in Input, endpoint string) any {
	if _, denied := gate(ctx, sc, freeDeny); denied != nil {
		return denied
	}
	var req freeRoundReq
	_ = json.Unmarshal(in.Body, &req)
	logx.WithContext(ctx).Infof("[cb|im] %s product=%s txns=%d body=%s", endpoint, req.ProductWallet, len(req.Transactions), string(in.Body))
	return freeRoundResultsRsp{Results: []ackRsp{{Code: codeOK, Message: "Successful"}}}
}

func FreeRoundPlaceBet(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	return freeRoundAck(ctx, sc, in, "FreeRoundPlaceBet")
}

func FreeRoundWinResult(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	return freeRoundAck(ctx, sc, in, "FreeRoundWinResult")
}

// FreezeWithdrawal is acknowledged only: the gateway has no withdrawal-hold plumbing, and IM is always answered 0.
func FreezeWithdrawal(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	if _, denied := gate(ctx, sc, ackDeny); denied != nil {
		return denied
	}
	var req freezeReq
	_ = json.Unmarshal(in.Body, &req)
	logx.WithContext(ctx).Infof("[cb|im] FreezeWithdrawal action=%d type=%s members=%v", req.ActionId, req.Type, req.MemberCodeList)
	return ackRsp{Code: codeOK, Message: "Successful"}
}

// GetApproval (IM ESports 401) answers whether the player has the funds for a bet. It does no session check: the call carries no GameId
// to scope the token, and the PlaceBet that follows validates it.
func GetApproval(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	cfg, denied := gate(ctx, sc, balanceDeny)
	if denied != nil {
		return denied
	}
	var req getApprovalReq
	if err := json.Unmarshal(in.Body, &req); err != nil {
		return balanceRsp{Code: codeInvalidArg, Message: "invalid request"}
	}
	if req.PlayerId == "" {
		return balanceRsp{Code: codePlayerNoExst, Message: "Player does not exist."}
	}
	b, err := sc.Flow.BalanceOf(ctx, venCode, loginName(cfg, req.PlayerId), "")
	if err != nil || b == nil {
		return balanceRsp{Code: codePlayerNoExst, Message: "Player does not exist."}
	}
	if b.Yuan < float64(req.BetAmount) {
		return balanceRsp{Code: codeInsuffFund, Message: "Insufficient fund.", PlayerID: req.PlayerId, Currency: req.Currency, Balance: bal4(b.Yuan)}
	}
	return balanceRsp{Code: codeOK, Message: "Successful.", PlayerID: req.PlayerId, Currency: req.Currency, Balance: bal4(b.Yuan)}
}

// ---- key exchange ---------------------------------------------------------------------------------

func keyDeny(code int, msg string) any { return map[string]any{"Code": code, "Message": msg} }

// GetKey (GET /im/GetKey) is what IM calls during the Partner/KeyAuth handshake to fetch the operator public key. The call carries no
// signature headers, so the IP allowlist is the only gate. Exactly one key is published: the configured key_id with the public key
// derived from private_key.
func GetKey(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	cfg, denied := gate(ctx, sc, keyDeny)
	if denied != nil {
		return denied
	}
	if cfg.KeyId == "" {
		return map[string]any{"Code": 505, "Message": "operator key_id not configured"}
	}
	pub, err := vim.OperatorPublicKey(cfg)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|im] GetKey: %v", err)
		return map[string]any{"Code": 505, "Message": "operator private_key not configured"}
	}
	return map[string]any{"Keys": []map[string]any{{"KeyId": cfg.KeyId, "Algorithm": "Ed25519", "PublicKey": pub}}, "Code": 0, "Message": "Success"}
}

// KeyAuth (POST /im/KeyAuth) is how IM announces its latest signing key. IM's key set is fetched (Partner/GetKey), the request is verified
// against the key named by X-Key-Id, and acknowledged. The announced key is logged, not stored: nothing verifies IM's signatures on the
// wallet callbacks yet (they are IP-allowlisted).
func KeyAuth(ctx context.Context, sc *svc.ServiceContext, in Input) any {
	cfg, denied := gate(ctx, sc, keyDeny)
	if denied != nil {
		return denied
	}
	if err := sc.IM.VerifyInbound(ctx, cfg, in.Method, in.Path, in.RawQuery, in.Body, in.Header); err != nil {
		logx.WithContext(ctx).Errorf("[cb|im] KeyAuth verify failed: %v", err)
		return map[string]any{"Code": 801, "Message": "Invalid Signature"}
	}
	logx.WithContext(ctx).Infof("[cb|im] KeyAuth accepted: IM key id=%s body=%s", in.Header.Get("X-Key-Id"), string(in.Body))
	return map[string]any{"Code": "0", "Message": "Success"}
}
