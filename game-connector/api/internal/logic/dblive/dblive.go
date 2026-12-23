// Package dblive holds the logic behind DBLive's wallet callbacks.
//
// DBLive posts an envelope {merchantCode, transferNo, params, signature, timestamp}; params is the business
// payload as a JSON string and signature is md5(params + wallet_md5_key). The signature also identifies the call:
// the answer to a call is remembered in the player's order list under its signature, and a call that comes again
// gets that answer back with the wallet untouched. Each bet of a round is an order of its own (named by its betId);
// a round's cancel or payout names them in betPayoutMap, or, when it does not, applies to the round's bets.
//
// Player names arrive with the lower-case merchant code in front. The order list is kept under the name as DBLive
// sends it (the legacy key); the wallet is called with the prefix removed.
package dblive

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vdb "oa.98ent.com/p9/game-connector/pkg/vendors/dblive"

	"github.com/zeromicro/go-zero/core/logx"
)

// DBLive answer codes.
const (
	codeOK         = 200
	codeBadParam   = 90000
	codeBadSign    = 8000
	codeNoUser     = 1000
	codeNoMoney    = 1002
	codeNoParent   = 2003
	codeOtherError = 99999
)

type envelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      string `json:"data,omitempty"` // the business answer, as a JSON string
	Signature string `json:"signature,omitempty"`
}

// failure is an answer with an error code. DBLive's legacy answers carry HTTP 400 or 500 for some of them; the
// status is kept.
func failure(httpStatus, code int, msg string) any {
	body := envelope{Code: code, Message: msg}
	if httpStatus == http.StatusOK {
		return body
	}
	return vendorhttp.Status{Code: httpStatus, Body: body}
}

var (
	errBadParam = failure(http.StatusOK, codeBadParam, "参数错误")
	errBadSign  = failure(http.StatusOK, codeBadSign, "签名验证失败")
	errNoUser   = failure(http.StatusBadRequest, codeNoUser, "会员不存在")
	errNoMoney  = failure(http.StatusBadRequest, codeNoMoney, "余额不足")
	errNoParent = failure(http.StatusBadRequest, codeNoParent, "Parent transaction not found")
	errOther    = failure(http.StatusInternalServerError, codeOtherError, "其他系统错误")
)

// BadBody is what a request that cannot be read gets.
var BadBody = errBadParam

// ---- the business answers (field names are DBLive's) ----------------------------------------------

type balanceRes struct {
	LoginName string  `json:"loginName"`
	Balance   float64 `json:"balance"`
}

type batchBalanceRes struct {
	Data []balanceRes // no json tag: DBLive's key is "Data"
}

type betDetail struct {
	BetID      int64   `json:"betId"`
	BetAmount  float64 `json:"betAmount"`
	BetPointID int64   `json:"betPointId"`
}

type betRes struct {
	LoginName     string      `json:"loginName"`
	Balance       float64     `json:"balance"`
	RealBetAmount float64     `json:"realBetAmount"`
	RealBetInfo   []betDetail `json:"realBetInfo"`
}

type cancelRes struct {
	LoginName      string  `json:"loginName"`
	Balance        float64 `json:"balance"`
	RollbackAmount float64 `json:"rollbackAmount"`
}

type payoutRes struct {
	LoginName  string  `json:"loginName"`
	Balance    float64 `json:"balance"`
	RealAmount float64 `json:"realAmount"`
	BadAmount  float64 `json:"badAmount"`
}

type merchantRes struct {
	MerchantCode string `json:"merchantCode"`
}

// ---- the business requests ------------------------------------------------------------------------

type balanceReq struct {
	LoginName string `json:"loginName"`
	Currency  string `json:"currency"`
}

type batchBalanceReq struct {
	LoginNames []string `json:"loginNames"`
}

type betReq struct {
	GameTypeID     int64       `json:"gameTypeId"`
	RoundNo        string      `json:"roundNo"`
	LoginName      string      `json:"loginName"`
	BetTime        int64       `json:"betTime"`
	BetTotalAmount float64     `json:"betTotalAmount"`
	Currency       string      `json:"currency"`
	BetInfo        []betDetail `json:"betInfo"`
}

type cancelReq struct {
	GameTypeID   int64                  `json:"gameTypeId"`
	RoundNo      string                 `json:"roundNo"`
	LoginName    string                 `json:"loginName"`
	CancelTime   int64                  `json:"cancelTime"`
	Currency     string                 `json:"currency"`
	BetPayoutMap map[string]json.Number `json:"betPayoutMap"` // betId -> amount to give back
}

type payoutReq struct {
	GameTypeID   int64                  `json:"gameTypeId"`
	RoundNo      string                 `json:"roundNo"`
	LoginName    string                 `json:"loginName"`
	PayoutAmount json.Number            `json:"payoutAmount"`
	Currency     string                 `json:"currency"`
	BetPayoutMap map[string]json.Number `json:"betPayoutMap"` // betId -> payout of that bet
}

type activityReq struct {
	LoginName    string  `json:"loginName"`
	Currency     string  `json:"currency"`
	PayoutTime   int64   `json:"payoutTime"`
	PayoutAmount float64 `json:"payoutAmount,string"`
	PayoutType   string  `json:"payoutType"` // DEDUCTION, PAYOUT, ROLLBACK
}

type rebateReq struct {
	DetailID     int64   `json:"detailId"`
	LoginName    string  `json:"loginName"`
	RewardAmount float64 `json:"rewardAmount"`
}

// ---- common ---------------------------------------------------------------------------------------

type call struct {
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	cfg vdb.Config
	req *types.DbliveReq
}

// begin loads the config and checks the signature; params is decoded into out. It returns the call, or the answer
// to give instead.
func begin(ctx context.Context, sc *svc.ServiceContext, req *types.DbliveReq, out any) (*call, any) {
	cfg, err := vendorcfg.Load[vdb.Config](ctx, sc.VendorCfg, vdb.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|dblive] no config: %v", err)
		return nil, errOther
	}
	if !cfg.SignatureOK(req.Params, req.Signature) {
		logx.WithContext(ctx).Errorf("[cb|dblive] bad signature")
		return nil, errBadSign
	}
	if out != nil {
		if err := json.Unmarshal([]byte(req.Params), out); err != nil {
			logx.WithContext(ctx).Errorf("[cb|dblive] bad params: %v", err)
			return nil, errBadParam
		}
	}
	return &call{sc: sc, f: sc.Flow, cfg: cfg, req: req}, nil
}

// reply wraps a business answer in the signed envelope.
func (c *call) reply(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return errOther
	}
	return envelope{Code: codeOK, Message: "Success", Data: string(b), Signature: c.cfg.CallbackSign(string(b))}
}

func tag(login, key string) string { return "[cb|dblive|u=" + login + "|k=" + key + "]" }

// locked runs fn under the player's wallet lock (the player is named by their platform account).
func (c *call) locked(ctx context.Context, account string, fn func(ctx context.Context) any) any {
	var out any
	err := c.f.WithUser(ctx, walletflow.ParseUsername(account), func(ctx context.Context) error { out = fn(ctx); return nil })
	if err != nil {
		logx.WithContext(ctx).Errorf("%s lock failed: %v", tag(account, ""), err)
		return errOther
	}
	return out
}

func (c *call) balance(ctx context.Context, account, ccy string) (*walletflow.Balance, error) {
	if ccy == "" {
		ccy = vdb.FallbackCurrency
	}
	b, err := c.f.BalanceOf(ctx, vdb.Code, account, ccy)
	if err != nil {
		return nil, err
	}
	if b.Code != int32(wallet.Code_SUCCESS) {
		return nil, errNotFound
	}
	return b, nil
}

type notFound struct{}

func (notFound) Error() string { return "no such player" }

var errNotFound error = notFound{}

// seen is the order this call's signature already produced, or nil.
func (c *call) seen(ctx context.Context, login string) *orders.Info {
	o, _ := c.f.Orders().ByTransID(ctx, login, c.req.Signature)
	return o
}

func (c *call) failed(ctx context.Context, login, roundID, key, reason string) {
	c.f.Orders().Failed(ctx, &orders.Info{IntTransId: c.sc.ID.String(), UserID: login, RoundID: roundID, TransId: key}, c.req, reason)
}

// save records an order under the player's name as DBLive sends it.
func (c *call) save(ctx context.Context, login string, o *orders.Info) {
	now := time.Now()
	o.UserID, o.CreateTime, o.UpdateTime = login, now, now
	o.IntTransId = c.sc.ID.String()
	c.f.Orders().Save(ctx, o, c.req, nil, "")
}

func sortedKeys(m map[string]json.Number) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func gameKey(id int64) string { return strconv.FormatInt(id, 10) }

func atMs(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// ---- getBalance / getBatchBalance -----------------------------------------------------------------

func GetBalance(ctx context.Context, sc *svc.ServiceContext, req *types.DbliveReq) any {
	var p balanceReq
	c, refused := begin(ctx, sc, req, &p)
	if refused != nil {
		return refused
	}
	b, err := c.balance(ctx, c.cfg.RemovePrefix(p.LoginName), p.Currency)
	if err != nil {
		logx.WithContext(ctx).Errorf("%s getBalance failed: %v", tag(p.LoginName, ""), err)
		return failure(http.StatusOK, codeNoUser, "会员不存在")
	}
	return c.reply(balanceRes{LoginName: p.LoginName, Balance: b.Yuan})
}

func GetBatchBalance(ctx context.Context, sc *svc.ServiceContext, req *types.DbliveReq) any {
	var p batchBalanceReq
	c, refused := begin(ctx, sc, req, &p)
	if refused != nil {
		return refused
	}
	res := batchBalanceRes{}
	for _, login := range p.LoginNames {
		row := balanceRes{LoginName: login}
		if b, err := c.balance(ctx, c.cfg.RemovePrefix(login), ""); err == nil {
			row.Balance = b.Yuan
		}
		res.Data = append(res.Data, row)
	}
	return c.reply(res)
}

// ---- betConfirm -----------------------------------------------------------------------------------

func BetConfirm(ctx context.Context, sc *svc.ServiceContext, req *types.DbliveReq) any {
	var p betReq
	c, refused := begin(ctx, sc, req, &p)
	if refused != nil {
		return refused
	}
	account := c.cfg.RemovePrefix(p.LoginName)
	return c.locked(ctx, account, func(ctx context.Context) any {
		if o := c.seen(ctx, p.LoginName); o != nil {
			return c.reply(betRes{LoginName: p.LoginName, Balance: money.ToYuan(o.BalanceNew), RealBetAmount: p.BetTotalAmount, RealBetInfo: p.BetInfo})
		}
		before, err := c.balance(ctx, account, p.Currency)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s betConfirm: %v", tag(p.LoginName, p.RoundNo), err)
			return errNoUser
		}
		if before.Yuan < p.BetTotalAmount {
			return errNoMoney
		}
		var last *walletflow.Balance
		var done []betDetail
		real := 0.0
		for _, bet := range p.BetInfo {
			id := strconv.FormatInt(bet.BetID, 10)
			after, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vdb.Code, Username: account, GameKey: gameKey(p.GameTypeID), OrderKey: id,
				RoundNo: p.RoundNo, Currency: p.Currency, Amount: bet.BetAmount, At: atMs(p.BetTime)})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s betConfirm: bet %s failed: %v", tag(p.LoginName, id), id, err)
				c.failed(ctx, p.LoginName, p.RoundNo, id, "CreateOrder failed: "+err.Error())
				continue
			}
			last, done, real = after, append(done, bet), real+bet.BetAmount
			c.save(ctx, p.LoginName, &orders.Info{TransId: id, OrderID: p.RoundNo, RoundID: p.RoundNo, Currency: p.Currency, Amount: money.ToMinor(bet.BetAmount),
				TransType: "bet", GameKey: gameKey(p.GameTypeID), Balance: after.Minor + money.ToMinor(bet.BetAmount), BalanceNew: after.Minor,
				Status: orders.StatusOpen, WalletLogId: strconv.FormatInt(after.OrderID, 10)})
			c.queueOpen(ctx, account, id)
		}
		if last == nil {
			logx.WithContext(ctx).Errorf("%s betConfirm: every bet of round %s failed", tag(p.LoginName, p.RoundNo), p.RoundNo)
			return errOther
		}
		// The call's own record, under its signature: a resend finds it.
		c.save(ctx, p.LoginName, &orders.Info{TransId: req.Signature, OrderID: p.RoundNo, RoundID: p.RoundNo, Currency: p.Currency, Amount: money.ToMinor(real),
			TransType: "bet_req", GameKey: gameKey(p.GameTypeID), Balance: before.Minor, BalanceNew: last.Minor, Status: orders.StatusOpen})
		return c.reply(betRes{LoginName: p.LoginName, Balance: last.Yuan, RealBetAmount: real, RealBetInfo: done})
	})
}

// ---- betCancel ------------------------------------------------------------------------------------

func BetCancel(ctx context.Context, sc *svc.ServiceContext, req *types.DbliveReq) any {
	var p cancelReq
	c, refused := begin(ctx, sc, req, &p)
	if refused != nil {
		return refused
	}
	account := c.cfg.RemovePrefix(p.LoginName)
	return c.locked(ctx, account, func(ctx context.Context) any {
		if o := c.seen(ctx, p.LoginName); o != nil {
			return c.reply(cancelRes{LoginName: p.LoginName, Balance: money.ToYuan(o.BalanceNew), RollbackAmount: money.ToYuan(o.Amount)})
		}
		before, err := c.balance(ctx, account, p.Currency)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s betCancel: %v", tag(p.LoginName, p.RoundNo), err)
			return errNoUser
		}
		// What to cancel, and how much of each to give back.
		type item struct {
			id     string
			refund float64
		}
		var items []item
		if len(p.BetPayoutMap) > 0 {
			for _, id := range sortedKeys(p.BetPayoutMap) {
				amt, err := p.BetPayoutMap[id].Float64()
				if err != nil {
					logx.WithContext(ctx).Errorf("%s betCancel: bad amount for bet %s", tag(p.LoginName, id), id)
					continue
				}
				items = append(items, item{id, amt})
			}
		} else {
			// No list: every bet of the round that is still open. The player's list is newest first, so the first
			// record of a bet says where it stands.
			list, _ := c.f.Orders().List(ctx, p.LoginName)
			seen := map[string]bool{}
			for _, o := range list {
				if o == nil || seen[o.TransId] {
					continue
				}
				seen[o.TransId] = true
				if o.RoundID == p.RoundNo && o.TransType == "bet" && o.Status != orders.StatusCancelled {
					items = append(items, item{o.TransId, money.ToYuan(o.Amount)})
				}
			}
			if len(items) == 0 {
				return errNoParent
			}
		}
		var last *walletflow.Balance
		total := 0.0
		for _, it := range items {
			after, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vdb.Code, Username: account, GameKey: gameKey(p.GameTypeID), OrderKey: it.id,
				Currency: p.Currency, Refund: it.refund})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s betCancel: cancel %s failed: %v", tag(p.LoginName, it.id), it.id, err)
				c.failed(ctx, p.LoginName, p.RoundNo, it.id, "CancelOrder failed: "+err.Error())
				continue
			}
			last, total = after, total+it.refund
			c.save(ctx, p.LoginName, &orders.Info{TransId: it.id, OrderID: p.RoundNo, RoundID: p.RoundNo, Currency: p.Currency, Amount: money.ToMinor(it.refund),
				TransType: "cancel", GameKey: gameKey(p.GameTypeID), Balance: before.Minor, BalanceNew: after.Minor, Status: orders.StatusCancelled,
				WalletLogId: strconv.FormatInt(after.OrderID, 10)})
			c.dequeue(ctx, account, it.id)
		}
		if last == nil {
			logx.WithContext(ctx).Errorf("%s betCancel: every cancel of round %s failed", tag(p.LoginName, p.RoundNo), p.RoundNo)
			return errOther
		}
		c.save(ctx, p.LoginName, &orders.Info{TransId: req.Signature, OrderID: p.RoundNo, RoundID: p.RoundNo, Currency: p.Currency, Amount: money.ToMinor(total),
			TransType: "cancel_req", GameKey: gameKey(p.GameTypeID), Balance: before.Minor, BalanceNew: last.Minor, Status: orders.StatusCancelled})
		return c.reply(cancelRes{LoginName: p.LoginName, Balance: last.Yuan, RollbackAmount: total})
	})
}

// ---- gamePayout -----------------------------------------------------------------------------------

func GamePayout(ctx context.Context, sc *svc.ServiceContext, req *types.DbliveReq) any {
	var p payoutReq
	c, refused := begin(ctx, sc, req, &p)
	if refused != nil {
		return refused
	}
	account := c.cfg.RemovePrefix(p.LoginName)
	return c.locked(ctx, account, func(ctx context.Context) any {
		if o := c.seen(ctx, p.LoginName); o != nil {
			return c.reply(payoutRes{LoginName: p.LoginName, Balance: money.ToYuan(o.BalanceNew), RealAmount: money.ToYuan(o.Amount)})
		}
		before, err := c.balance(ctx, account, p.Currency)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s gamePayout: %v", tag(p.LoginName, p.RoundNo), err)
			return errNoUser
		}
		// What to settle: the bets named with their payouts, or, with no list, the round's first bet with the one payout.
		type item struct {
			id     string
			payout float64
		}
		var items []item
		if len(p.BetPayoutMap) > 0 {
			for _, id := range sortedKeys(p.BetPayoutMap) {
				amt, err := p.BetPayoutMap[id].Float64()
				if err != nil {
					logx.WithContext(ctx).Errorf("%s gamePayout: bad payout for bet %s", tag(p.LoginName, id), id)
					continue
				}
				if o, _ := c.f.Orders().ByTransID(ctx, p.LoginName, id); o == nil {
					logx.WithContext(ctx).Errorf("%s gamePayout: no such bet %s", tag(p.LoginName, id), id)
					continue
				}
				items = append(items, item{id, amt})
			}
		} else {
			amt, err := p.PayoutAmount.Float64()
			if err != nil {
				return errOther
			}
			first, _ := c.f.Orders().FirstByRoundID(ctx, p.LoginName, p.RoundNo)
			if first == nil {
				return errNoParent
			}
			items = append(items, item{first.TransId, amt})
		}
		var last *walletflow.Balance
		total := 0.0
		for _, it := range items {
			after, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vdb.Code, Username: account, GameKey: gameKey(p.GameTypeID), OrderKey: it.id,
				Currency: p.Currency, Payout: it.payout})
			if err != nil {
				logx.WithContext(ctx).Errorf("%s gamePayout: settle %s failed: %v", tag(p.LoginName, it.id), it.id, err)
				c.failed(ctx, p.LoginName, p.RoundNo, it.id, "SettleOrder failed: "+err.Error())
				continue
			}
			last, total = after, total+it.payout
			c.save(ctx, p.LoginName, &orders.Info{TransId: it.id, OrderID: p.RoundNo, RoundID: p.RoundNo, Currency: p.Currency, Amount: money.ToMinor(it.payout),
				TransType: "payout", GameKey: gameKey(p.GameTypeID), Balance: before.Minor, BalanceNew: after.Minor, Status: orders.StatusSettled,
				WalletLogId: strconv.FormatInt(after.OrderID, 10)})
			c.settled(ctx, account, it.id)
		}
		if last == nil {
			logx.WithContext(ctx).Errorf("%s gamePayout: every settle of round %s failed", tag(p.LoginName, p.RoundNo), p.RoundNo)
			return errOther
		}
		c.save(ctx, p.LoginName, &orders.Info{TransId: req.Signature, OrderID: p.RoundNo, RoundID: p.RoundNo, Currency: p.Currency, Amount: money.ToMinor(total),
			TransType: "payout", GameKey: gameKey(p.GameTypeID), Balance: before.Minor, BalanceNew: last.Minor, Status: orders.StatusSettled})
		return c.reply(payoutRes{LoginName: p.LoginName, Balance: last.Yuan, RealAmount: total})
	})
}

// ---- activityPayout / activityRebate / playerbetting ----------------------------------------------

// ActivityPayout moves activity and tip money. A DEDUCTION takes it (an order of its own, named by the envelope's
// transferNo); a PAYOUT or ROLLBACK pays it, against that order when it is known, else as a credit with no bet.
func ActivityPayout(ctx context.Context, sc *svc.ServiceContext, req *types.DbliveReq) any {
	var p activityReq
	c, refused := begin(ctx, sc, req, &p)
	if refused != nil {
		return refused
	}
	account, key := c.cfg.RemovePrefix(p.LoginName), strconv.FormatInt(req.TransferNo, 10)
	return c.locked(ctx, account, func(ctx context.Context) any {
		if o := c.seen(ctx, p.LoginName); o != nil {
			return c.reply(payoutRes{LoginName: p.LoginName, Balance: money.ToYuan(o.BalanceNew), RealAmount: money.ToYuan(o.Amount)})
		}
		var after *walletflow.Balance
		var err error
		transType, status := "payout", orders.StatusSettled
		switch p.PayoutType {
		case "DEDUCTION":
			transType, status = "bet", orders.StatusOpen
			after, err = c.f.Bet(ctx, walletflow.BetIn{VenCode: vdb.Code, Username: account, GameKey: vdb.GameKey, OrderKey: key,
				Currency: p.Currency, Amount: p.PayoutAmount, At: atMs(p.PayoutTime)})
		case "PAYOUT", "ROLLBACK":
			if c.f.Orders().IntID(ctx, account, key) > 0 {
				after, err = c.f.Settle(ctx, walletflow.SettleIn{VenCode: vdb.Code, Username: account, GameKey: vdb.GameKey, OrderKey: key, Currency: p.Currency, Payout: p.PayoutAmount})
			} else {
				after, err = c.f.Direct(ctx, walletflow.DirectIn{VenCode: vdb.Code, Username: account, GameKey: vdb.GameKey, OrderKey: key, Currency: p.Currency, Amount: p.PayoutAmount})
			}
		default:
			logx.WithContext(ctx).Errorf("%s activityPayout: unknown payoutType %q", tag(p.LoginName, key), p.PayoutType)
			return errOther
		}
		if err != nil {
			logx.WithContext(ctx).Errorf("%s activityPayout %s failed: %v", tag(p.LoginName, key), p.PayoutType, err)
			c.failed(ctx, p.LoginName, key, req.Signature, p.PayoutType+" failed: "+err.Error())
			return errOther
		}
		c.save(ctx, p.LoginName, &orders.Info{TransId: req.Signature, OrderID: key, RoundID: key, Currency: p.Currency, Amount: money.ToMinor(p.PayoutAmount),
			TransType: transType, GameKey: vdb.GameKey, BalanceNew: after.Minor, Status: status, WalletLogId: strconv.FormatInt(after.OrderID, 10)})
		return c.reply(payoutRes{LoginName: p.LoginName, Balance: after.Yuan, RealAmount: p.PayoutAmount})
	})
}

// PlayerBetting is DBLive's betting push; it only wants our merchant code back. The legacy gateway did not check
// the signature here and neither does this.
func PlayerBetting(ctx context.Context, sc *svc.ServiceContext, req *types.DbliveReq) any {
	cfg, err := vendorcfg.Load[vdb.Config](ctx, sc.VendorCfg, vdb.Code)
	if err != nil {
		return errOther
	}
	c := &call{cfg: cfg}
	return c.reply(merchantRes{MerchantCode: cfg.MerchantCode})
}

// ActivityRebate credits a rebate: money with no bet, keyed by the rebate's detailId.
func ActivityRebate(ctx context.Context, sc *svc.ServiceContext, req *types.DbliveReq) any {
	var p rebateReq
	c, refused := begin(ctx, sc, req, &p)
	if refused != nil {
		return refused
	}
	account, key := c.cfg.RemovePrefix(p.LoginName), strconv.FormatInt(p.DetailID, 10)
	return c.locked(ctx, account, func(ctx context.Context) any {
		if c.seen(ctx, p.LoginName) != nil {
			return c.reply(merchantRes{MerchantCode: c.cfg.MerchantCode})
		}
		after, err := c.f.Direct(ctx, walletflow.DirectIn{VenCode: vdb.Code, Username: account, GameKey: vdb.GameKey, OrderKey: key, Amount: p.RewardAmount})
		if err != nil {
			logx.WithContext(ctx).Errorf("%s activityRebate failed: %v", tag(p.LoginName, key), err)
			c.failed(ctx, p.LoginName, key, req.Signature, "DirectCredit failed: "+err.Error())
			return errOther
		}
		c.save(ctx, p.LoginName, &orders.Info{TransId: req.Signature, OrderID: key, RoundID: key, Amount: money.ToMinor(p.RewardAmount), TransType: "rebate",
			GameKey: vdb.GameKey, BalanceNew: after.Minor, Status: orders.StatusSettled, WalletLogId: strconv.FormatInt(after.OrderID, 10)})
		return c.reply(merchantRes{MerchantCode: c.cfg.MerchantCode})
	})
}

// ---- sweeper queues -------------------------------------------------------------------------------

// queueOpen puts a bet the callback opened on the settle sweeper's queue, under the platform account name, as the legacy gateway
// did. A failed enqueue is only logged: the bet was placed.
func (c *call) queueOpen(ctx context.Context, account, betNo string) {
	if err := c.sc.DBLiveQueues.Fetch.Enqueue(ctx, account, betNo); err != nil {
		logx.WithContext(ctx).Infof("%s queueing the open bet failed (ignored): %v", tag(account, betNo), err)
	}
}

// dequeue takes a cancelled bet off the settle queue.
func (c *call) dequeue(ctx context.Context, account, betNo string) {
	if err := c.sc.DBLiveQueues.Fetch.Dequeue(ctx, account, betNo); err != nil {
		logx.WithContext(ctx).Infof("%s dequeue of the cancelled bet failed (ignored): %v", tag(account, betNo), err)
	}
}

// settled takes a paid bet off the settle queue and queues it for its valid bet.
func (c *call) settled(ctx context.Context, account, betNo string) {
	c.dequeue(ctx, account, betNo)
	if err := c.sc.DBLiveQueues.Valid.Enqueue(ctx, account, betNo); err != nil {
		logx.WithContext(ctx).Infof("%s queueing the valid bet failed (ignored): %v", tag(account, betNo), err)
	}
}
