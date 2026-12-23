// Package fiveg holds the logic behind 5G's wallet callbacks (authenticate, logout, getbalance, bet, result, reward, resultex).
// Every answer is HTTP 200 {status_code, ...} with balances in integer cents: 0 success, 1 failure, 2 not processed (and, on
// bet, a repeated txn_id), 3 insufficient balance.
//
// A bet opens an order under its txn_id; the result settles it and is recorded as "<txn_id>_result"; resultex, which names the
// player by member_id, settles under "<txn_id>_ex"; a reward is recorded as "reward_<bonus_id>". A repeat of any of them is
// answered with the balance its first answer left.
package fiveg

import (
	"context"
	"errors"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/ledger/callback"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vfg "oa.98ent.com/p9/game-connector/pkg/vendors/fiveg"

	"github.com/zeromicro/go-zero/core/logx"
)

type statusOnly struct {
	StatusCode int `json:"status_code"`
}

type statusBalance struct {
	StatusCode int    `json:"status_code"`
	Balance    uint64 `json:"balance"`
}

type authRsp struct {
	StatusCode int    `json:"status_code"`
	MemberID   string `json:"member_id,omitempty"`
	MemberName string `json:"member_name,omitempty"`
	Balance    uint64 `json:"balance"`
}

// What a query that cannot be bound gets, per call (the vendor's own shapes).
var (
	BadAuth     any = authRsp{StatusCode: 1}
	BadLogout   any = statusOnly{StatusCode: 1}
	BadBalance  any = statusBalance{StatusCode: 1}
	BadBet      any = statusBalance{StatusCode: 1}
	BadResult   any = statusBalance{StatusCode: 1}
	BadReward   any = statusBalance{StatusCode: 1}
	BadResultEx any = statusOnly{StatusCode: 1}
)

// noSession is the answer for an access_token that is unknown or expired.
var noSession = statusOnly{StatusCode: 1}

// cents is a balance in yuan as the unsigned cents 5G speaks.
func cents(yuan float64) uint64 { return uint64(money.FloorMinor(yuan, 2)) }

func centsToYuan(c uint64) float64 { return float64(c) / 100 }

// blank reports whether a field the vendor must send is empty (a zero value fails the legacy required binding).
func blank(vals ...string) bool {
	for _, v := range vals {
		if v == "" {
			return true
		}
	}
	return false
}

func session(ctx context.Context, sc *svc.ServiceContext, token string) *vfg.Session {
	s, err := sc.FiveGSessions.Find(ctx, token)
	if err != nil || s == nil {
		return nil
	}
	return s
}

func Authenticate(ctx context.Context, sc *svc.ServiceContext, req *types.FivegAuthReq) any {
	if blank(req.AccessToken) {
		return BadAuth
	}
	s := session(ctx, sc, req.AccessToken)
	if s == nil {
		return noSession
	}
	bal, err := sc.Flow.BalanceOf(ctx, vfg.Code, s.Username, s.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|fiveg|u=%s] authenticate balance failed: %v", s.Username, err)
		return authRsp{StatusCode: 1}
	}
	return authRsp{StatusCode: 0, MemberID: s.Username, MemberName: s.Username, Balance: cents(bal.Yuan)}
}

func Logout(ctx context.Context, sc *svc.ServiceContext, req *types.FivegTokenReq) any {
	if blank(req.AccessToken) {
		return BadLogout
	}
	_ = sc.FiveGSessions.Delete(ctx, req.AccessToken)
	return statusOnly{StatusCode: 0}
}

func GetBalance(ctx context.Context, sc *svc.ServiceContext, req *types.FivegBalanceReq) any {
	if blank(req.AccessToken) {
		return BadBalance
	}
	s := session(ctx, sc, req.AccessToken)
	if s == nil {
		return noSession
	}
	bal, err := sc.Flow.BalanceOf(ctx, vfg.Code, s.Username, s.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|fiveg|u=%s] getbalance failed: %v", s.Username, err)
		return statusBalance{StatusCode: 1}
	}
	return statusBalance{StatusCode: 0, Balance: cents(bal.Yuan)}
}

// refused is an answer given before any money moves: a blank parameter or an unknown token.
type refused struct{ r any }

func (*refused) Error() string { return "fiveg: refused" }

// errDone is a result-ex that has nothing to do because the round was already settled (by it, or by result).
var errDone = errors.New("fiveg: round already settled")

// job is a money request after the checks: the request, the session it came with and the bet it refers to.
type job[R any] struct {
	req  *R
	user string
	ccy  string
}

// answers is how one endpoint replies: the body for a refused or failed call, a lock failure, a success.
type answers struct {
	lock, fail any
	ok         func(res callback.Result) any
}

func (a answers) reply(res callback.Result, err error) any {
	var ref *refused
	switch {
	case errors.As(err, &ref):
		return ref.r
	case errors.Is(err, callback.ErrLock):
		return a.lock
	case err != nil:
		return a.fail
	}
	return a.ok(res)
}

// stored is the balance a duplicate answers with: the one the first answer left, in cents as stored.
func stored(res callback.Result) uint64 { return uint64(res.Row.BalanceNew) }

func open[R any](ctx context.Context, sc *svc.ServiceContext, req *R, token string, bad any, blanks bool) (*job[R], error) {
	if blanks {
		return nil, &refused{bad}
	}
	s := session(ctx, sc, token)
	if s == nil {
		return nil, &refused{noSession}
	}
	return &job[R]{req: req, user: s.Username, ccy: s.Currency}, nil
}

// BetWallet, ResultWallet, RewardWallet and ResultExWallet are 5G's side of the money callbacks (handler/callback.Vendor).
type BetWallet struct{}

func (BetWallet) Open(ctx context.Context, sc *svc.ServiceContext, req *types.FivegBetReq) (*job[types.FivegBetReq], error) {
	return open(ctx, sc, req, req.AccessToken, BadBet, blank(req.AccessToken, req.TxnId, req.GameId) || req.TotalBet == 0)
}

func (BetWallet) Reply(_ context.Context, _ *job[types.FivegBetReq], res callback.Result, err error) any {
	if err == callback.ErrInsufficient { // the balance was below the stake: refused with the balance
		return statusBalance{StatusCode: 3, Balance: cents(res.Before.Yuan)}
	}
	return answers{statusBalance{StatusCode: 1}, statusBalance{StatusCode: 1}, func(res callback.Result) any {
		if res.Duplicate {
			return statusBalance{StatusCode: 2, Balance: stored(res)}
		}
		return statusBalance{StatusCode: 0, Balance: cents(res.After.Yuan)}
	}}.reply(res, err)
}

func Bet(ctx context.Context, sc *svc.ServiceContext, j *job[types.FivegBetReq]) (callback.Result, error) {
	req := j.req
	return sc.Callback.Bet(ctx, callback.Event{
		Vendor: vfg.Code, Account: j.user, Key: req.TxnId, OrderKey: req.TxnId, RoundID: req.TxnId, RoundNo: req.TxnId, GameKey: req.GameId,
		Currency: j.ccy, Amount: money.ToMinor(centsToYuan(req.TotalBet)), At: time.UnixMilli(int64(req.Ts) * 1000), Request: req,
		FastDuplicate: true, CheckFunds: true,
		Audit: func(row *orders.Info, res callback.Result) { // balances in cents, the balance before floored to cents
			row.Balance, row.BalanceNew = money.FloorMinor(res.Before.Yuan, 2), int64(cents(res.After.Yuan))
		},
	})
}

// settleEvent is the settle of round txn under orderKey, kept as recordKey. The valid bet confirmed is the stake on record.
func settleEvent(sc *svc.ServiceContext, bet *orders.Info, user, ccy, game, txn, orderKey, recordKey string, win uint64, req any) callback.Event {
	var betYuan float64
	var prevIntID string
	if bet != nil {
		betYuan, prevIntID = money.ToYuan(bet.Amount), bet.IntTransId
	}
	return callback.Event{
		Vendor: vfg.Code, Account: user, Key: recordKey, OrderKey: orderKey, RoundID: txn, GameKey: game, Currency: ccy,
		Amount: money.ToMinor(centsToYuan(win)), Request: req, FastDuplicate: true,
		BeforeMoney: func(ctx context.Context, _ callback.Event, _ walletflow.Balance) (callback.Fill, error) {
			if orderKey != txn { // the wallet order is the one the bet opened
				if id := sc.Flow.Orders().IntID(ctx, user, txn); id > 0 {
					_ = sc.Flow.Orders().SetIntID(ctx, user, orderKey, id)
				}
			}
			return callback.Fill{}, nil
		},
		Audit: func(row *orders.Info, res callback.Result) {
			row.OrderID, row.Balance, row.BalanceNew, row.LastIntTransId = txn, 0, int64(cents(res.After.Yuan)), prevIntID
		},
		AfterMoney: func(ctx context.Context, _ callback.Event, _ callback.Result) {
			if err := sc.Flow.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vfg.Code, Username: user, GameKey: game, OrderKey: txn, Valid: betYuan}); err != nil {
				logx.WithContext(ctx).Infof("[cb|fiveg|u=%s|k=%s] confirm valid failed (ignored) txn=%s: %v", user, txn, txn, err)
			}
		},
	}
}

type ResultWallet struct{}

func (ResultWallet) Open(ctx context.Context, sc *svc.ServiceContext, req *types.FivegResultReq) (*job[types.FivegResultReq], error) {
	return open(ctx, sc, req, req.AccessToken, BadResult, blank(req.AccessToken, req.TxnId, req.GameId))
}

func (ResultWallet) Reply(_ context.Context, _ *job[types.FivegResultReq], res callback.Result, err error) any {
	return answers{statusBalance{StatusCode: 2}, statusBalance{StatusCode: 2}, func(res callback.Result) any {
		if res.Duplicate {
			return statusBalance{StatusCode: 0, Balance: stored(res)}
		}
		return statusBalance{StatusCode: 0, Balance: cents(res.After.Yuan)}
	}}.reply(res, err)
}

func Result(ctx context.Context, sc *svc.ServiceContext, j *job[types.FivegResultReq]) (callback.Result, error) {
	req := j.req
	bet, _ := sc.Flow.Orders().ByTransID(ctx, j.user, req.TxnId)
	return sc.Callback.Settle(ctx, settleEvent(sc, bet, j.user, j.ccy, req.GameId, req.TxnId, req.TxnId, req.TxnId+"_result", req.TotalWin, req))
}

type RewardWallet struct{}

func (RewardWallet) Open(ctx context.Context, sc *svc.ServiceContext, req *types.FivegRewardReq) (*job[types.FivegRewardReq], error) {
	return open(ctx, sc, req, req.AccessToken, BadReward, blank(req.AccessToken, req.BonusId))
}

func (RewardWallet) Reply(_ context.Context, _ *job[types.FivegRewardReq], res callback.Result, err error) any {
	return answers{statusBalance{StatusCode: 1}, statusBalance{StatusCode: 2}, func(res callback.Result) any {
		if res.Duplicate {
			return statusBalance{StatusCode: 0, Balance: stored(res)}
		}
		return statusBalance{StatusCode: 0, Balance: cents(res.After.Yuan)}
	}}.reply(res, err)
}

func Reward(ctx context.Context, sc *svc.ServiceContext, j *job[types.FivegRewardReq]) (callback.Result, error) {
	req := j.req
	key := "reward_" + req.BonusId
	return sc.Callback.Direct(ctx, callback.Event{
		Vendor: vfg.Code, Account: j.user, Key: key, OrderKey: key, RoundID: req.BonusId, RoundNo: req.BonusId, GameKey: req.GameId, Currency: j.ccy,
		Amount: money.ToMinor(centsToYuan(req.BonusAmount)), Request: req, FastDuplicate: true,
		Audit: func(row *orders.Info, res callback.Result) {
			row.TransType, row.OrderID, row.Balance, row.BalanceNew = "reward", req.BonusId, 0, int64(cents(res.After.Yuan))
		},
	})
}

type ResultExWallet struct{}

func (ResultExWallet) Open(_ context.Context, _ *svc.ServiceContext, req *types.FivegResultExReq) (*job[types.FivegResultExReq], error) {
	if blank(req.MemberId, req.TxnId) {
		return nil, &refused{BadResultEx}
	}
	return &job[types.FivegResultExReq]{req: req, user: req.MemberId}, nil
}

func (ResultExWallet) Reply(_ context.Context, _ *job[types.FivegResultExReq], res callback.Result, err error) any {
	if errors.Is(err, errDone) || (err == nil && res.Duplicate) {
		return statusOnly{StatusCode: 0}
	}
	return answers{statusOnly{StatusCode: 2}, statusOnly{StatusCode: 2}, func(callback.Result) any { return statusOnly{StatusCode: 0} }}.reply(res, err)
}

// ResultEx settles a round the player never got a result for. It is done when result-ex or result already settled the round.
func ResultEx(ctx context.Context, sc *svc.ServiceContext, j *job[types.FivegResultExReq]) (callback.Result, error) {
	req := j.req
	settledByResult := func(ctx context.Context) error {
		if cached, _ := sc.Flow.Orders().ByTransID(ctx, j.user, req.TxnId+"_result"); cached != nil {
			return errDone
		}
		return nil
	}
	bet, _ := sc.Flow.Orders().ByTransID(ctx, j.user, req.TxnId)
	ccy := ""
	if bet != nil {
		ccy = bet.Currency
	}
	exKey := req.TxnId + "_ex"
	e := settleEvent(sc, bet, j.user, ccy, req.GameId, req.TxnId, exKey, exKey, req.TotalWin, req)
	e.BeforeLock = func(ctx context.Context, _ callback.Event) error { return settledByResult(ctx) }
	e.BeforeDuplicate = func(ctx context.Context, _ callback.Event, _ walletflow.Balance) error { return settledByResult(ctx) }
	return sc.Callback.Settle(ctx, e)
}
