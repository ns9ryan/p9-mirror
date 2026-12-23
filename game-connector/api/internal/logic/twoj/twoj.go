// Package twoj holds the logic behind 2J's wallet callbacks.
//
// Every answer is {"header":{code,msg,timestamp},"result":...}. Amounts are integer li (1 yuan = 1000 li); the
// wallet takes yuan and the order list keeps units of 1e-4 yuan.
//
// A round (draw_id) is one wallet order, keyed by draw_id: the first bet creates it, later bets of the round
// (fishing) are added to it, and the payout settles the whole round. trans_no only identifies a repeat. A round
// can get several payouts: a wallet order settles once, so each later one takes back what was paid and settles
// again with the new total.
//
// 2J retries only when it gets a non-200 status; a 200 with a failure code is final. So a failure that might be
// transient is answered HTTP 500, and a final one HTTP 200.
package twoj

import (
	"context"
	"errors"
	"math"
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
	vtj "oa.98ent.com/p9/game-connector/pkg/vendors/twoj"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	actBet, actPayout, actCancel = 1, 2, 3

	codeOK      = 0
	codeParam   = 100000
	codeFail    = 500000
	codeNoUser  = 500001
	codeBadSign = 500008

	// codeRetry is internal: answer HTTP 500 (body code codeFail) so that 2J retries.
	codeRetry = -1
)

type header struct {
	Code      int    `json:"code"`
	Msg       string `json:"msg"`
	Timestamp int64  `json:"timestamp"`
}

type rsp struct {
	Header header `json:"header"`
	Result any    `json:"result,omitempty"`
}

type balResult struct {
	OpID            string `json:"op_id"`
	AvailableAmount int64  `json:"availableAmount"`
}

type batchItem struct {
	Code            int    `json:"code"`
	OpID            string `json:"op_id"`
	AvailableAmount int64  `json:"availableAmount"`
}

type batchResult struct {
	Data []batchItem `json:"data"`
}

func send(code int, msg string, result any) any {
	out := rsp{Header: header{Code: code, Msg: msg, Timestamp: time.Now().UnixMilli()}, Result: result}
	if code == codeRetry {
		out.Header.Code = codeFail
		return vendorhttp.Status{Code: 500, Body: out}
	}
	return out
}

// BadBody is what a body that is not valid JSON gets.
var BadBody = rsp{Header: header{Code: codeParam, Msg: "invalid request"}}

func yuan(li int64) float64 { return float64(li) / 1000 }
func toLi(y float64) int64  { return int64(math.Round(y * 1000)) }

// signed checks mch, ts and sign of the query string against the raw body.
func signed(ctx context.Context, sc *svc.ServiceContext) bool {
	cfg, err := vtj.LoadConfig(ctx, sc.VendorCfg)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|2j] config unavailable, request refused: %v", err)
		return false
	}
	if !cfg.SignOK(vendorhttp.Body(ctx), vendorhttp.Query(ctx, "mch"), vendorhttp.Query(ctx, "ts"), vendorhttp.Query(ctx, "sign")) {
		logx.WithContext(ctx).Infof("[cb|2j] invalid signature mch=%s", vendorhttp.Query(ctx, "mch"))
		return false
	}
	return true
}

var badSign = rsp{Header: header{Code: codeBadSign, Msg: "invalid signature"}}

func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.TwojBalanceReq) any {
	if !signed(ctx, sc) {
		return badSign
	}
	if req.OpID == "" {
		return send(codeParam, "invalid parameter", nil)
	}
	b, err := sc.Flow.BalanceOf(ctx, vtj.Code, req.OpID, "")
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|2j|u=%s] balance query failed: %v", req.OpID, err)
		return send(noUserCode(req.OpID), "user not exist", nil)
	}
	return send(codeOK, "", balResult{OpID: req.OpID, AvailableAmount: toLi(b.Yuan)})
}

func Profile(ctx context.Context, sc *svc.ServiceContext, req *types.TwojBalanceReq) any {
	if !signed(ctx, sc) {
		return badSign
	}
	if req.OpID == "" {
		return send(codeParam, "invalid parameter", nil)
	}
	return send(codeOK, "", map[string]any{"nickname": req.OpID, "gender": 0})
}

// Business acknowledges the optional per-game statistics push.
// ponytail: nothing consumes this data; store it only if reporting needs it.
func Business(ctx context.Context, sc *svc.ServiceContext, _ *types.TwojAnyReq) any {
	if !signed(ctx, sc) {
		return badSign
	}
	return send(codeOK, "", nil)
}

func Transfer(ctx context.Context, sc *svc.ServiceContext, req *types.TwojTransferReq) any {
	if !signed(ctx, sc) {
		return badSign
	}
	o := req.Order
	code, msg, bal := process(ctx, sc, req.OpID, req.Action, o.TransNo, o.DrawID, strconv.Itoa(o.GameID), o.Amount, o.Extra, req)
	if code != codeOK {
		return send(code, msg, nil)
	}
	return send(codeOK, "", balResult{OpID: req.OpID, AvailableAmount: bal})
}

func BatchTransfer(ctx context.Context, sc *svc.ServiceContext, req *types.TwojBatchReq) any {
	if !signed(ctx, sc) {
		return badSign
	}
	items := make([]batchItem, 0, len(req.Orders))
	failed, retry, first := 0, false, ""
	for _, o := range req.Orders {
		code, msg, bal := process(ctx, sc, o.OpID, req.Action, o.TransNo, req.DrawID, strconv.Itoa(req.GameID), o.Amount, o.Extra, o)
		if code != codeOK {
			failed++
			if first == "" {
				first = msg
			}
		}
		if code == codeRetry {
			retry, code = true, codeFail
		}
		items = append(items, batchItem{Code: code, OpID: o.OpID, AvailableAmount: bal})
	}
	// One retryable item makes the whole call a 500 so 2J resends it; the items already applied are idempotent
	// on trans_no, so the resend only redoes the failed ones.
	if retry {
		return send(codeRetry, first, batchResult{Data: items})
	}
	// header.code is non-zero only when every player failed (2J treats it as all failed).
	hc := codeOK
	if len(items) > 0 && failed == len(items) {
		hc = codeFail
	}
	return send(hc, first, batchResult{Data: items})
}

// noUserCode: an op_id that is not ours is final; anything else is a failed lookup worth a retry.
func noUserCode(user string) int {
	if walletflow.ParseUsername(user) == 0 {
		return codeNoUser
	}
	return codeRetry
}

// betFailCode: insufficient balance is final, any other wallet error may be transient.
func betFailCode(err error) int {
	if walletflow.IsInsufficientBalance(err) || (err != nil && strings.Contains(err.Error(), "insufficient balance")) {
		return codeFail
	}
	return codeRetry
}

type txn struct {
	sc   *svc.ServiceContext
	f    *walletflow.Flow
	user string
	tag  string
	raw  any
}

func (t *txn) save(ctx context.Context, ccy, game, transID, drawID, transType string, status int, stake, bal, balNew float64, walletLog int64, lastInt string) {
	now := time.Now()
	t.f.Orders().Save(ctx, &orders.Info{
		TransId: transID, OrderID: drawID, RoundID: drawID, UserID: t.user, GameID: game, GameKey: game,
		Amount: money.ToMinor(stake), Currency: ccy, TransType: transType, Balance: money.ToMinor(bal), BalanceNew: money.ToMinor(balNew),
		CreateTime: now, UpdateTime: now, Status: status, IntTransId: t.sc.ID.String(), LastIntTransId: lastInt,
		WalletLogId: strconv.FormatInt(walletLog, 10),
	}, t.raw, nil, "")
}

// failed leaves an audit row for a wallet call that did not go through.
func (t *txn) failed(ctx context.Context, drawID, transNo, reason string, err error) {
	t.f.Orders().Failed(ctx, &orders.Info{IntTransId: t.sc.ID.String(), UserID: t.user, RoundID: drawID, TransId: transNo}, t.raw, reason+": "+errText(err))
}

func errText(err error) string {
	if err == nil {
		return "nil"
	}
	return err.Error()
}

func (t *txn) enqueue(ctx context.Context, drawID string) {
	if err := t.sc.TwoJQueue.Enqueue(ctx, t.user, drawID); err != nil {
		logx.WithContext(ctx).Errorf("%s queueing for the settle sweeper failed: %v", t.tag, err)
	}
}

func (t *txn) dequeue(ctx context.Context, drawID string) {
	if err := t.sc.TwoJQueue.Dequeue(ctx, t.user, drawID); err != nil {
		logx.WithContext(ctx).Errorf("%s leaving the settle queue failed: %v", t.tag, err)
	}
}

// process applies one bet, payout or cancel for one player. It returns the code, a message and the balance in li.
func process(ctx context.Context, sc *svc.ServiceContext, user string, action int, transNo, drawID, game string, amountLi int64, ex types.TwojExtra, raw any) (int, string, int64) {
	if user == "" || transNo == "" || drawID == "" || game == "0" {
		return codeParam, "invalid parameter", 0
	}
	if action == actPayout && ex.RefDrawID != "" {
		drawID = ex.RefDrawID // banker payout (game 3022): settle the round the bet was booked under
	}
	t := &txn{sc: sc, f: sc.Flow, user: user, tag: "[cb|2j|u=" + user + "|k=" + transNo + "]", raw: raw}
	lg := logx.WithContext(ctx)
	lg.Infof("%s action=%d draw=%s game=%s amount=%d", t.tag, action, drawID, game, amountLi)

	// A cancel reuses the bet's trans_no, so it gets its own key for the repeat check.
	dupKey := transNo
	if action == actCancel {
		dupKey += "|cancel"
	}
	dup := func(ctx context.Context) (int64, bool) {
		if o, _ := t.f.Orders().ByTransID(ctx, user, dupKey); o != nil {
			return toLi(money.ToYuan(o.BalanceNew)), true
		}
		return 0, false
	}
	if b, ok := dup(ctx); ok {
		return codeOK, "", b
	}

	code, msg, bal := codeRetry, "lock timeout", int64(0)
	if err := t.f.WithUser(ctx, walletflow.ParseUsername(user), func(ctx context.Context) error {
		code, msg, bal = t.run(ctx, action, transNo, dupKey, drawID, game, amountLi, ex, dup)
		return nil
	}); err != nil {
		lg.Errorf("%s lock failed: %v", t.tag, err)
		return codeRetry, "lock timeout", 0
	}
	return code, msg, bal
}

func (t *txn) run(ctx context.Context, action int, transNo, dupKey, drawID, game string, amountLi int64, ex types.TwojExtra, dup func(context.Context) (int64, bool)) (int, string, int64) {
	user, f, lg := t.user, t.f, logx.WithContext(ctx)
	if b, ok := dup(ctx); ok { // again, under the lock
		return codeOK, "", b
	}
	bv, err := f.BalanceOf(ctx, vtj.Code, user, "")
	if err != nil {
		lg.Errorf("%s balance query failed: %v", t.tag, err)
		return noUserCode(user), "user not exist", 0
	}
	bal, ccy := bv.Yuan, bv.Currency
	fail := func(code int, msg string) (int, string, int64) { return code, msg, toLi(bal) }
	last, _ := f.Orders().LastByOrderID(ctx, user, drawID)

	switch action {
	case actBet:
		if amountLi >= 0 {
			return fail(codeParam, "bet amount must be negative")
		}
		if last != nil && last.Status == orders.StatusSettled {
			return fail(codeFail, "round already settled")
		}
		if toLi(bal) < -amountLi {
			return fail(codeFail, "not enough balance")
		}
		stake := yuan(-amountLi)
		if last != nil && last.Status == orders.StatusOpen {
			// a further bet in an open round grows the round's order; the stored amount is the running total
			b, err := f.Append(ctx, walletflow.AppendIn{VenCode: vtj.Code, Username: user, GameKey: game, OrderKey: drawID, RoundNo: drawID, Currency: last.Currency, Extra: stake})
			if err != nil {
				lg.Errorf("%s bet append failed: %v", t.tag, err)
				t.failed(ctx, drawID, transNo, "AppendBet failed", err)
				return fail(betFailCode(err), "bet failed")
			}
			t.save(ctx, last.Currency, game, transNo, drawID, "bet", orders.StatusOpen, money.ToYuan(last.Amount)+stake, bal, b.Yuan, b.OrderID, last.IntTransId)
			t.enqueue(ctx, drawID)
			return codeOK, "", toLi(b.Yuan)
		}
		b, err := f.Bet(ctx, walletflow.BetIn{VenCode: vtj.Code, Username: user, GameKey: game, OrderKey: drawID, RoundNo: drawID, Currency: ccy, Amount: stake})
		if err != nil {
			lg.Errorf("%s bet create failed: %v", t.tag, err)
			t.failed(ctx, drawID, transNo, "CreateOrder failed", err)
			return fail(betFailCode(err), "bet failed")
		}
		t.save(ctx, ccy, game, transNo, drawID, "bet", orders.StatusOpen, stake, bal, b.Yuan, b.OrderID, "")
		t.enqueue(ctx, drawID)
		return codeOK, "", toLi(b.Yuan)

	case actPayout:
		return t.payout(ctx, transNo, drawID, game, amountLi, ex, last, bal)

	case actCancel:
		return t.cancel(ctx, transNo, dupKey, drawID, last, bal)
	}
	return fail(codeParam, "unknown action")
}

func (t *txn) payout(ctx context.Context, transNo, drawID, game string, amountLi int64, ex types.TwojExtra, last *orders.Info, bal float64) (int, string, int64) {
	user, f, lg := t.user, t.f, logx.WithContext(ctx)
	fail := func(code int, msg string) (int, string, int64) { return code, msg, toLi(bal) }
	if amountLi < 0 {
		return fail(codeParam, "payout amount must not be negative")
	}
	rd := t.sc.TwoJRounds.Get(ctx, user, drawID)
	if rd != nil && rd.Final {
		// the sweeper settled this round from 2J's history: a late payout must not add again
		lg.Infof("%s payout after the sweeper settled draw=%s, ignored", t.tag, drawID)
		return codeOK, "", toLi(bal)
	}
	var stake, prev float64
	switch {
	case rd != nil:
		stake, prev = rd.Stake, rd.Paid
	case last != nil && last.Status == orders.StatusOpen:
		stake = money.ToYuan(last.Amount)
	default:
		lg.Errorf("%s payout without an open bet draw=%s", t.tag, drawID)
		return fail(codeFail, "no open bet for draw_id")
	}
	if last == nil {
		return fail(codeFail, "no open bet for draw_id")
	}

	// Fishing holds a small stake, then 2J nets any rebuy into the payout, so total_bet can exceed the booked
	// stake. Raise the order's bet to the real total_bet before settling: the append debits the difference and
	// the same difference is added to the payout, so the player's net is exactly what 2J's amount says.
	// ponytail: the first payout only; a later payout carrying a bigger total_bet is not raised.
	var raised float64
	if rd == nil && ex.TotalBet != nil {
		if e := yuan(int64(*ex.TotalBet)) - stake; e > 0 {
			if bal < e {
				lg.Infof("%s bet raise %.3f skipped: balance %.3f too low", t.tag, e, bal)
			} else if b, err := f.Append(ctx, walletflow.AppendIn{VenCode: vtj.Code, Username: user, GameKey: game, OrderKey: drawID, RoundNo: drawID, Currency: last.Currency, Extra: e}); err != nil {
				lg.Infof("%s bet raise failed: %v", t.tag, err)
				t.failed(ctx, drawID, transNo, "AppendBet (raise) failed", err)
			} else {
				raised, stake = e, stake+e
				// remember the raised stake so a retry of this payout does not append again
				t.save(ctx, last.Currency, game, transNo+"|raise", drawID, "bet", orders.StatusOpen, stake, bal, b.Yuan, b.OrderID, last.IntTransId)
			}
		}
	}

	cum := prev + yuan(amountLi) + raised
	if rd != nil {
		if _, err := f.Rollback(ctx, walletflow.RollbackIn{VenCode: vtj.Code, Username: user, GameKey: last.GameKey, OrderKey: drawID, Currency: last.Currency, Amount: prev}); err != nil &&
			!errors.Is(err, wallet.ErrInvalidOrderStatus) {
			lg.Errorf("%s payout rollback failed: %v", t.tag, err)
			t.failed(ctx, drawID, transNo, "RollbackOrder failed", err)
			return fail(codeRetry, "settle failed")
		}
	}
	b, err := f.Settle(ctx, walletflow.SettleIn{VenCode: vtj.Code, Username: user, GameKey: game, OrderKey: drawID, Currency: last.Currency, Payout: cum})
	if err != nil {
		lg.Errorf("%s payout settle failed: %v", t.tag, err)
		t.failed(ctx, drawID, transNo, "SettleOrder failed", err)
		return fail(codeRetry, "settle failed")
	}
	if err := t.sc.TwoJRounds.Set(ctx, user, drawID, vtj.Round{Stake: stake, Paid: cum}); err != nil {
		lg.Errorf("%s saving the round state failed: %v", t.tag, err)
	}

	// ConfirmValid is write-once. extra_business.valid_bet / total_bet are the real turnover when 2J sends them,
	// even as 0 (a fishing session with no play holds a stake but bets 0). Without either (slots) the stake is
	// the valid bet, confirmed on the first payout only.
	// ponytail: assumes a payout carrying total_bet closes the round; confirm with 2J.
	var valid float64
	confirm := true
	switch {
	case ex.ValidBet != nil:
		valid = yuan(int64(*ex.ValidBet))
	case ex.TotalBet != nil:
		valid = yuan(int64(*ex.TotalBet))
	case rd == nil:
		valid = stake
	default:
		confirm = false
	}
	if valid = math.Min(valid, stake); confirm && valid > 0 { // the wallet refuses more than the stake
		if err := f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vtj.Code, Username: user, GameKey: game, OrderKey: drawID, Valid: valid, BetCap: stake}); err != nil {
			lg.Infof("%s confirm valid failed (ignored): %v", t.tag, err)
		}
	}
	t.save(ctx, last.Currency, game, transNo, drawID, "settle", orders.StatusSettled, stake, bal, b.Yuan, b.OrderID, last.IntTransId)
	t.dequeue(ctx, drawID)
	return codeOK, "", toLi(b.Yuan)
}

func (t *txn) cancel(ctx context.Context, transNo, dupKey, drawID string, last *orders.Info, bal float64) (int, string, int64) {
	user, f, lg := t.user, t.f, logx.WithContext(ctx)
	fail := func(code int, msg string) (int, string, int64) { return code, msg, toLi(bal) }
	orig, _ := f.Orders().ByTransID(ctx, user, transNo)
	if orig == nil || last == nil || last.Status == orders.StatusCancelled {
		// This bet never landed (2J cancels bets whose call failed) or the round is already cancelled: success,
		// so that 2J stops retrying.
		return codeOK, "", toLi(bal)
	}
	if last.Amount != orig.Amount {
		// an append has no inverse, so one leg of a multi-bet round cannot be backed out
		lg.Errorf("%s cancel of one appended leg unsupported draw=%s", t.tag, drawID)
		return fail(codeFail, "cannot cancel a single leg of a multi-bet round")
	}
	stake := money.ToYuan(last.Amount)
	if last.Status == orders.StatusSettled {
		// settled: take the payout back first, then close the order
		var payout float64
		if rd := t.sc.TwoJRounds.Get(ctx, user, drawID); rd != nil {
			payout = rd.Paid // the total over every payout in the round
		} else {
			payout = money.ToYuan(last.BalanceNew-last.Balance) + stake
		}
		if toLi(bal) < toLi(payout) {
			return fail(codeFail, "balance not enough to cancel")
		}
		if _, err := f.Rollback(ctx, walletflow.RollbackIn{VenCode: vtj.Code, Username: user, GameKey: last.GameKey, OrderKey: drawID, Currency: last.Currency, Amount: payout}); err != nil {
			lg.Errorf("%s cancel rollback failed: %v", t.tag, err)
			return fail(codeRetry, "cancel failed")
		}
	}
	b, err := f.Cancel(ctx, walletflow.CancelIn{VenCode: vtj.Code, Username: user, GameKey: last.GameKey, OrderKey: drawID, Currency: last.Currency, Refund: stake})
	if err != nil {
		lg.Errorf("%s cancel failed: %v", t.tag, err)
		t.failed(ctx, drawID, transNo, "CancelOrder failed", err)
		return fail(codeRetry, "cancel failed")
	}
	t.save(ctx, last.Currency, last.GameKey, dupKey, drawID, "cancel", orders.StatusCancelled, stake, bal, b.Yuan, b.OrderID, last.IntTransId)
	t.dequeue(ctx, drawID)
	return codeOK, "", toLi(b.Yuan)
}
