// Package win568 holds the logic behind 568WIN's wallet callbacks: GetBalance, Deduct, Settle, Rollback, Cancel, Bonus,
// GetBetStatus and ReturnStake. Every answer is HTTP 200 JSON with an ErrorCode (see the api spec).
//
// A bet is the "bet" record keyed by betKey(TransferCode, TransactionId). Its life is kept in separate marker records in the
// player's order list: "settle_<key>" (Amount is the WinLoss paid), "void_<key>" and "rb_<key>". Markers are looked up in Redis
// only: the audit table never forgets a row, so a marker removed after a Rollback would come back from it.
//
// A bet is queued for the sweeper (internal/vendors/win568/sweep.go) when Deduct opens it, and leaves the queue when Settle or Cancel
// closes it; a Rollback of a settle puts it back.
package win568

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	v568 "oa.98ent.com/p9/game-connector/pkg/vendors/win568"

	"github.com/zeromicro/go-zero/core/logx"
)

// 568Win Seamless Wallet error codes.
const (
	errOK                = 0
	errNoMember          = 1
	errIPNotAllowed      = 2
	errSystem            = 3
	errBadKey            = 4
	errNoBalance         = 5
	errBetNotExist       = 6
	errInternal          = 7
	errAlreadySettled    = 2001
	errAlreadyCanceled   = 2002
	errAlreadyRolledBack = 2003
	errDuplicateRef      = 5003
)

// balanceRsp is the common answer of GetBalance, Settle, Rollback, Cancel, Bonus and ReturnStake.
type balanceRsp struct {
	AccountName  string  `json:"AccountName"`
	Balance      float64 `json:"Balance"`
	ErrorCode    int     `json:"ErrorCode"`
	ErrorMessage string  `json:"ErrorMessage"`
}

// deductRsp is Deduct's answer: balanceRsp plus the amount deducted.
type deductRsp struct {
	AccountName  string  `json:"AccountName"`
	Balance      float64 `json:"Balance"`
	BetAmount    float64 `json:"BetAmount"`
	ErrorCode    int     `json:"ErrorCode"`
	ErrorMessage string  `json:"ErrorMessage"`
}

// betStatusRsp is GetBetStatus's answer.
type betStatusRsp struct {
	TransferCode  string  `json:"TransferCode"`
	TransactionId string  `json:"TransactionId"`
	Status        string  `json:"Status"`
	WinLoss       float64 `json:"WinLoss"`
	Stake         float64 `json:"Stake"`
	ErrorCode     int     `json:"ErrorCode"`
	ErrorMessage  string  `json:"ErrorMessage"`
}

// BadBody is what a body that is not JSON gets.
var BadBody any = balanceRsp{ErrorCode: errSystem, ErrorMessage: "invalid request"}

type getBalanceReq struct {
	CompanyKey string `json:"CompanyKey"`
	Username   string `json:"Username"`
}

type deductReq struct {
	CompanyKey    string         `json:"CompanyKey"`
	Username      string         `json:"Username"`
	TransferCode  string         `json:"TransferCode"`
	TransactionId string         `json:"TransactionId"`
	Amount        float64        `json:"Amount"`
	BetTime       string         `json:"BetTime"`
	ProductType   int            `json:"ProductType"`
	GameType      int            `json:"GameType"`
	NewGameType   int            `json:"NewGameType"`
	GameId        int            `json:"GameId"`
	PlayerIp      string         `json:"PlayerIp"`
	GameRoundId   string         `json:"GameRoundId"`
	OrderDetail   string         `json:"OrderDetail"`
	Gpid          int            `json:"Gpid"`
	ExtraInfo     map[string]any `json:"ExtraInfo"`
}

type settleReq struct {
	CompanyKey      string  `json:"CompanyKey"`
	Username        string  `json:"Username"`
	TransferCode    string  `json:"TransferCode"`
	TransactionId   string  `json:"TransactionId"`
	WinLoss         float64 `json:"WinLoss"`
	ProductType     int     `json:"ProductType"`
	GameType        int     `json:"GameType"`
	GameCode        string  `json:"GameCode"`
	ResultType      int     `json:"ResultType"`
	GameResult      string  `json:"GameResult"`
	CommissionStake float64 `json:"CommissionStake"`
	Turnover        float64 `json:"Turnover"`
	Gpid            int     `json:"Gpid"`
	SettleTime      string  `json:"SettleTime"`
}

type rollbackReq struct {
	CompanyKey    string `json:"CompanyKey"`
	Username      string `json:"Username"`
	TransferCode  string `json:"TransferCode"`
	TransactionId string `json:"TransactionId"`
}

type cancelReq struct {
	CompanyKey    string `json:"CompanyKey"`
	Username      string `json:"Username"`
	TransferCode  string `json:"TransferCode"`
	IsCancelAll   bool   `json:"IsCancelAll"`
	TransactionId string `json:"TransactionId"`
}

type bonusReq struct {
	CompanyKey    string  `json:"CompanyKey"`
	Username      string  `json:"Username"`
	TransferCode  string  `json:"TransferCode"`
	TransactionId string  `json:"TransactionId"`
	Amount        float64 `json:"Amount"`
	BonusTime     string  `json:"BonusTime"`
	ProductType   int     `json:"ProductType"`
	GameType      int     `json:"GameType"`
	NewGameType   int     `json:"NewGameType"`
}

type getBetStatusReq struct {
	CompanyKey    string `json:"CompanyKey"`
	Username      string `json:"Username"`
	TransferCode  string `json:"TransferCode"`
	TransactionId string `json:"TransactionId"`
}

// returnStakeReq: a 3rd-party sportsbook partial stake reduction (a partial cash-out while the bet keeps running).
type returnStakeReq struct {
	CompanyKey      string  `json:"CompanyKey"`
	Username        string  `json:"Username"`
	TransferCode    string  `json:"TransferCode"`
	TransactionId   string  `json:"TransactionId"`
	CurrentStake    float64 `json:"CurrentStake"`
	ReturnStakeTime string  `json:"ReturnStakeTime"`
}

// ---- shared helpers -------------------------------------------------------------------------------

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// floorBal floors (never rounds up) a balance for 568Win's 2 decimals, so a displayed balance never exceeds what the player can
// spend.
func floorBal(v float64) float64 { return money.FloorBal(v, 2) }

// betKey is the wallet order key of one bet. ProductType 1/3/5/7 send TransactionId == TransferCode (or omit it), which
// collapses to the bare TransferCode; ProductType 9 can carry several bets under one TransferCode, told apart by TransactionId.
func betKey(transferCode, transactionID string) string {
	if transactionID == "" || transactionID == transferCode {
		return transferCode
	}
	return transferCode + "_" + transactionID
}

// gameKeyFor is the game key the wallet validates: "ProductType-GameType" (t_game.ven_key for 568WIN). ProductType 9 carries
// the real game id in NewGameType.
func gameKeyFor(productType, gameType, newGameType int) string {
	gt := gameType
	if productType == 9 && newGameType != 0 {
		gt = newGameType
	}
	return fmt.Sprintf("%d-%d", productType, gt)
}

// parseTime accepts 568Win's ISO 8601 timestamps; an unparsable one is now, not a reason to refuse the callback.
func parseTime(s string) time.Time {
	if s == "" {
		return time.Now()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	if t, err := time.Parse("2006-01-02T15:04:05", s); err == nil {
		return t
	}
	return time.Now()
}

// isFreeBet reports whether ExtraInfo carries a promotionRewardCode: what makes a Deduct of 0 a valid SBO Sports FreeBet.
func isFreeBet(extraInfo map[string]any) bool {
	code, _ := extraInfo["promotionRewardCode"].(string)
	return code != ""
}

func balOK(name string, bal float64) balanceRsp { return balErr(errOK, "No Error", name, bal) }
func balErr(code int, msg, name string, bal float64) balanceRsp {
	return balanceRsp{AccountName: name, Balance: floorBal(bal), ErrorCode: code, ErrorMessage: msg}
}
func deductOK(name string, bal, betAmt float64) deductRsp {
	return deductErr(errOK, "No Error", name, bal, betAmt)
}
func deductErr(code int, msg, name string, bal, betAmt float64) deductRsp {
	return deductRsp{AccountName: name, Balance: floorBal(bal), BetAmount: round2(betAmt), ErrorCode: code, ErrorMessage: msg}
}
func statusErr(tc, txn string, code int, msg string) betStatusRsp {
	return betStatusRsp{TransferCode: tc, TransactionId: txn, ErrorCode: code, ErrorMessage: msg}
}

// call is one verified request.
type call struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
}

// start checks the caller's IP, decodes the raw body into dst and checks its CompanyKey (in the legacy order). deny builds the
// answer of the endpoint for an error; a non-nil answer ends the call. key reads CompanyKey out of the decoded request.
func start[R any](ctx context.Context, sc *svc.ServiceContext, dst *R, key func(*R) string, deny func(code int, msg string) any) (*call, any) {
	cfg, err := vendorcfg.Load[v568.Config](ctx, sc.VendorCfg, v568.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|win568] config unavailable, request refused: %v", err)
		return nil, deny(errSystem, "system error")
	}
	if !cfg.IPAllowed(middleware.IPFrom(ctx)) {
		return nil, deny(errIPNotAllowed, "ip address not allowed")
	}
	if err := json.Unmarshal(vendorhttp.Body(ctx), dst); err != nil {
		return nil, deny(errSystem, "invalid request")
	}
	if !cfg.KeyOK(key(dst)) {
		return nil, deny(errBadKey, "company key is invalid")
	}
	return &call{ctx: ctx, sc: sc, f: sc.Flow}, nil
}

func denyBal(code int, msg string) any    { return balErr(code, msg, "", 0) }
func denyDeduct(code int, msg string) any { return deductErr(code, msg, "", 0, 0) }

// locked runs fn under the player's wallet lock; failing to get it is lockFailed.
func (c *call) locked(account string, lockFailed any, fn func(ctx context.Context) any) any {
	var out any
	err := c.f.WithUser(c.ctx, walletflow.ParseUsername(account), func(ctx context.Context) error {
		out = fn(ctx)
		return nil
	})
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[cb|win568|u=%s] lock failed: %v", account, err)
		return lockFailed
	}
	return out
}

func (c *call) currentBalance(ctx context.Context, account string) float64 {
	if b, err := c.f.BalanceOf(ctx, v568.Code, account, ""); err == nil && b != nil {
		return b.Yuan
	}
	return 0
}

// bet finds the bet record of a key: Redis, then the audit table.
func (c *call) bet(ctx context.Context, account, key string) *orders.Info {
	o, _ := c.f.Orders().ByTransID(ctx, account, key)
	return o
}

// marker finds a void_/settle_/rb_ marker, Redis only (see the package comment).
func (c *call) marker(ctx context.Context, account, marker string) *orders.Info {
	o, _ := c.f.Orders().Marker(ctx, account, marker)
	return o
}

func (c *call) remove(ctx context.Context, account, marker string) {
	if err := c.f.Orders().Remove(ctx, account, marker); err != nil {
		logx.WithContext(ctx).Errorf("[cb|win568|u=%s] remove marker %s failed: %v", account, marker, err)
	}
}

// betsUnderRound is every bet record (Deduct or Bonus) of a TransferCode, for IsCancelAll and a TransactionId-less Settle.
func (c *call) betsUnderRound(ctx context.Context, account, roundID string) []*orders.Info {
	bets, _ := c.f.Orders().RoundBets(ctx, account, roundID)
	return bets
}

// resolveBets returns the bet record(s) a Settle/Rollback/ReturnStake aims at, oldest first. ProductType 9 stores bets as
// TransferCode_TransactionId, but these calls may omit TransactionId: then every bet under the TransferCode is a candidate.
func (c *call) resolveBets(ctx context.Context, account, transferCode, transactionID string) []*orders.Info {
	if transactionID != "" {
		if bo := c.bet(ctx, account, betKey(transferCode, transactionID)); bo != nil {
			return []*orders.Info{bo}
		}
		return nil
	}
	bets := c.betsUnderRound(ctx, account, transferCode)
	slices.SortStableFunc(bets, func(a, b *orders.Info) int { return a.CreateTime.Compare(b.CreateTime) })
	return bets
}

// pickSettleTarget runs over bets sorted oldest first: it skips void bets looking for the first non-void one, and that bet alone
// decides the outcome. A settled bet found this way is not skipped in favour of a later running one; its terminal state blocks
// the Settle, like a duplicate settle of a single bet. All void reports the void.
func pickSettleTarget(bets []*orders.Info, isVoid, isSettled func(transID string) bool) (target *orders.Info, sawVoid, sawSettled bool) {
	for _, b := range bets {
		if isVoid(b.TransId) {
			sawVoid = true
			continue
		}
		if isSettled(b.TransId) {
			sawSettled = true
		} else {
			target = b
		}
		return
	}
	return
}

func walletLogID(id int64) string { return strconv.FormatInt(id, 10) }

// saveMarker records a void_/settle_/rb_ marker of a bet.
func (c *call) saveMarker(ctx context.Context, account, marker, transType string, status int, bet *orders.Info, amount, balanceNew int64, walletLog string, req any) {
	c.f.Orders().Save(ctx, &orders.Info{
		TransId: marker, OrderID: marker, UserID: account, RoundID: bet.RoundID, GameID: bet.GameKey, GameKey: bet.GameKey,
		Amount: amount, TransType: transType, BalanceNew: balanceNew, IntTransId: c.sc.ID.String(), WalletLogId: walletLog,
		Status: status, CreateTime: time.Now(),
	}, req, nil, "")
}

// saveRb records that a bet has just been rolled back (the marker Rollback, Cancel and GetBetStatus key off, and what makes a
// second Rollback a 2003).
func (c *call) saveRb(ctx context.Context, account, key string, bet *orders.Info, newBal int64) {
	c.saveMarker(ctx, account, "rb_"+key, "rollback", orders.StatusOpen, bet, 0, newBal, "", nil)
}

// ---- GetBalance -----------------------------------------------------------------------------------

// GetBalance answers the player's balance.
func GetBalance(ctx context.Context, sc *svc.ServiceContext, _ *types.Win568Req) any {
	var req getBalanceReq
	c, deny := start(ctx, sc, &req, func(r *getBalanceReq) string { return r.CompanyKey }, denyBal)
	if deny != nil {
		return deny
	}
	if req.Username == "" {
		return balErr(errNoMember, "member does not exist", "", 0)
	}
	bal, err := c.f.BalanceOf(ctx, v568.Code, req.Username, "")
	if err != nil || bal == nil {
		logx.WithContext(ctx).Errorf("[cb|win568|u=%s] GetBalance query failed: %v", req.Username, err)
		return balErr(errNoMember, "member does not exist", "", 0)
	}
	return balOK(req.Username, bal.Yuan)
}

// ---- Deduct ---------------------------------------------------------------------------------------

// Deduct opens a bet. A TransferCode that already has one is a duplicate (5003), except that on ProductType 3/7 a bigger Amount
// raises the running bet.
func Deduct(ctx context.Context, sc *svc.ServiceContext, _ *types.Win568Req) any {
	var req deductReq
	c, deny := start(ctx, sc, &req, func(r *deductReq) string { return r.CompanyKey }, denyDeduct)
	if deny != nil {
		return deny
	}
	if req.Username == "" || req.TransferCode == "" || req.Amount < 0 {
		return deductErr(errSystem, "invalid parameter", "", 0, 0)
	}
	// Amount 0 is only valid for an SBO Sports FreeBet (it carries a promotionRewardCode): a zero-stake bet that goes through the
	// normal lifecycle. Any other zero Deduct is refused with ErrorCode 7, per the vendor's own test harness.
	if req.Amount == 0 && !isFreeBet(req.ExtraInfo) {
		return deductErr(errInternal, "invalid amount", "", 0, 0)
	}
	key := betKey(req.TransferCode, req.TransactionId)

	// No fast path before the lock (unlike the other calls): a raise is a real change, not a replay, so the whole
	// duplicate/raise decision runs under the lock.
	return c.locked(req.Username, deductErr(errInternal, "lock failed", "", 0, 0), func(ctx context.Context) any {
		if existing := c.bet(ctx, req.Username, key); existing != nil {
			return c.deductExisting(ctx, &req, key, existing)
		}
		gameKey := gameKeyFor(req.ProductType, req.GameType, req.NewGameType)
		bal, err := c.f.BalanceOf(ctx, v568.Code, req.Username, "")
		if err != nil || bal == nil {
			return deductErr(errNoMember, "member does not exist", "", 0, 0)
		}
		created, err := c.f.Bet(ctx, walletflow.BetIn{
			VenCode: v568.Code, Username: req.Username, GameKey: gameKey, OrderKey: key, RoundNo: req.TransferCode,
			Amount: req.Amount, At: parseTime(req.BetTime),
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] Deduct create order failed: %v", req.Username, key, err)
			c.f.Orders().Failed(ctx, &orders.Info{UserID: req.Username, RoundID: req.TransferCode, TransId: key, IntTransId: c.sc.ID.String(), CreateTime: time.Now()}, req, "CreateOrder failed: "+err.Error())
			// every failure looks the same from here: tell a balance one from the balance already read
			if bal.Yuan < req.Amount || walletflow.IsInsufficientBalance(err) {
				return deductErr(errNoBalance, "not enough balance", req.Username, bal.Yuan, 0)
			}
			return deductErr(errInternal, "internal error", req.Username, bal.Yuan, 0)
		}
		c.f.Orders().Save(ctx, &orders.Info{
			TransId: key, OrderID: key, UserID: req.Username, RoundID: req.TransferCode, GameID: gameKey, GameKey: gameKey,
			Currency: bal.Currency, Amount: money.ToMinor(req.Amount), TransType: "bet", Balance: bal.Minor, BalanceNew: created.Minor,
			IntTransId: c.sc.ID.String(), WalletLogId: walletLogID(created.OrderID), Status: orders.StatusOpen, CreateTime: time.Now(),
		}, req, nil, "")
		c.enqueue(ctx, req.Username, key)
		return deductOK(req.Username, created.Yuan, req.Amount)
	})
}

// deductExisting is the status-then-ProductType decision for a TransferCode that already has a bet: void or settled gives 5003;
// ProductType 3/7 running with a bigger Amount raises it; a smaller one is 7; an equal one, or any other ProductType, is 5003.
func (c *call) deductExisting(ctx context.Context, req *deductReq, key string, existing *orders.Info) any {
	bal := c.currentBalance(ctx, req.Username)
	if c.marker(ctx, req.Username, "void_"+key) != nil || c.marker(ctx, req.Username, "settle_"+key) != nil {
		return deductErr(errDuplicateRef, "bet with same refno exists", req.Username, bal, 0)
	}
	if req.ProductType != 3 && req.ProductType != 7 {
		return deductErr(errDuplicateRef, "bet with same refno exists", req.Username, bal, 0)
	}
	existingStake := money.ToYuan(existing.Amount)
	switch {
	case req.Amount > existingStake:
		appended, err := c.f.Append(ctx, walletflow.AppendIn{
			VenCode: v568.Code, Username: req.Username, GameKey: existing.GameKey, OrderKey: key, RoundNo: req.TransferCode,
			Extra: req.Amount - existingStake, At: parseTime(req.BetTime),
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] Deduct raise failed: %v", req.Username, key, err)
			return deductErr(errInternal, "raise failed", req.Username, bal, 0)
		}
		existing.Amount = money.ToMinor(req.Amount)
		existing.BalanceNew = appended.Minor
		if err := c.f.Orders().Update(ctx, existing); err != nil {
			logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] update order after raise failed: %v", req.Username, key, err)
		}
		return deductOK(req.Username, appended.Yuan, req.Amount)
	case req.Amount < existingStake:
		return deductErr(errInternal, "raise amount must exceed current stake", req.Username, bal, 0)
	default:
		return deductErr(errDuplicateRef, "bet with same refno exists", req.Username, bal, 0)
	}
}

// ---- Settle ---------------------------------------------------------------------------------------

// Settle pays WinLoss on the first bet of the TransferCode that is not void.
func Settle(ctx context.Context, sc *svc.ServiceContext, _ *types.Win568Req) any {
	var req settleReq
	c, deny := start(ctx, sc, &req, func(r *settleReq) string { return r.CompanyKey }, denyBal)
	if deny != nil {
		return deny
	}
	if req.Username == "" || req.TransferCode == "" {
		return balErr(errSystem, "invalid parameter", "", 0)
	}
	return c.locked(req.Username, balErr(errInternal, "lock failed", "", 0), func(ctx context.Context) any {
		bets := c.resolveBets(ctx, req.Username, req.TransferCode, req.TransactionId)
		if len(bets) == 0 {
			return balErr(errBetNotExist, "bet not exists", "", 0)
		}
		bet, sawVoid, sawSettled := pickSettleTarget(bets,
			func(transID string) bool { return c.marker(ctx, req.Username, "void_"+transID) != nil },
			func(transID string) bool { return c.marker(ctx, req.Username, "settle_"+transID) != nil },
		)
		if bet == nil {
			bal := c.currentBalance(ctx, req.Username)
			switch {
			// void before settled: settling a voided bet would pay twice
			case sawVoid:
				return balErr(errAlreadyCanceled, "bet already canceled", req.Username, bal)
			case sawSettled:
				return balErr(errAlreadySettled, "bet already settled", req.Username, bal)
			default:
				return balErr(errBetNotExist, "bet not exists", "", 0)
			}
		}
		key := bet.TransId
		gameKey := bet.GameKey
		if gameKey == "" {
			// SettleReq has no NewGameType (568Win only sends it on Deduct/Bonus)
			gameKey = gameKeyFor(req.ProductType, req.GameType, 0)
		}
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{
			VenCode: v568.Code, Username: req.Username, GameKey: gameKey, OrderKey: key, Payout: req.WinLoss,
			Valid: req.CommissionStake, UpdateValid: req.CommissionStake != 0,
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] Settle failed: %v", req.Username, key, err)
			return balErr(errInternal, "settle failed", "", 0)
		}
		c.saveMarker(ctx, req.Username, "settle_"+key, "settle", orders.StatusSettled, &orders.Info{RoundID: req.TransferCode, GameKey: gameKey},
			money.ToMinor(req.WinLoss), settled.Minor, walletLogID(settled.OrderID), req)
		// a stale rollback marker must not block a later genuine Rollback
		c.remove(ctx, req.Username, "rb_"+key)
		c.dequeue(ctx, req.Username, key)
		return balOK(req.Username, settled.Yuan)
	})
}

// ---- Rollback -------------------------------------------------------------------------------------

// Rollback undoes a settle (taking the WinLoss back) or a cancel (taking the refunded stake back), so the bet runs again and can
// be settled once more.
func Rollback(ctx context.Context, sc *svc.ServiceContext, _ *types.Win568Req) any {
	var req rollbackReq
	c, deny := start(ctx, sc, &req, func(r *rollbackReq) string { return r.CompanyKey }, denyBal)
	if deny != nil {
		return deny
	}
	if req.Username == "" || req.TransferCode == "" {
		return balErr(errSystem, "invalid parameter", "", 0)
	}
	return c.locked(req.Username, balErr(errInternal, "lock failed", "", 0), func(ctx context.Context) any {
		bets := c.resolveBets(ctx, req.Username, req.TransferCode, req.TransactionId)
		if len(bets) == 0 {
			return balErr(errBetNotExist, "bet not exists", "", 0)
		}
		acted, sawRb := false, false
		lastBal := c.currentBalance(ctx, req.Username)
		for _, bet := range bets {
			key := bet.TransId
			settleMarker := c.marker(ctx, req.Username, "settle_"+key)
			voidMarker := c.marker(ctx, req.Username, "void_"+key)
			switch {
			case settleMarker != nil:
				rolled, err := c.f.Rollback(ctx, walletflow.RollbackIn{
					VenCode: v568.Code, Username: req.Username, GameKey: bet.GameKey, OrderKey: key, Category: 8, Amount: money.ToYuan(settleMarker.Amount),
				})
				if err != nil {
					logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] Rollback(settled) failed: %v", req.Username, key, err)
					continue
				}
				c.remove(ctx, req.Username, "settle_"+key)
				c.saveRb(ctx, req.Username, key, bet, rolled.Minor)
				// the bet runs again, awaiting its resettlement: back on the sweeper's queue
				c.enqueue(ctx, req.Username, key)
				lastBal = rolled.Yuan
				acted = true
			case voidMarker != nil:
				// 568Win re-Settles after this, so the stake the cancel refunded is taken back, putting the order back to what it
				// was before the cancel (a rollback of 0 would let the later Settle pay a stake the wallet no longer holds).
				rolled, err := c.f.Rollback(ctx, walletflow.RollbackIn{
					VenCode: v568.Code, Username: req.Username, GameKey: bet.GameKey, OrderKey: key, Category: 8, Amount: money.ToYuan(bet.Amount),
				})
				if err != nil {
					logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] Rollback(void) failed: %v", req.Username, key, err)
					continue
				}
				c.remove(ctx, req.Username, "void_"+key)
				c.saveRb(ctx, req.Username, key, bet, rolled.Minor)
				lastBal = rolled.Yuan
				acted = true
			default:
				// a running bet, never settled or voided, has nothing to undo, unless it was rolled back already (running plus a
				// live rb_ marker): that is 2003, not silence
				if c.marker(ctx, req.Username, "rb_"+key) != nil {
					sawRb = true
				}
			}
		}
		if !acted {
			if sawRb {
				return balErr(errAlreadyRolledBack, "bet already rollback", req.Username, lastBal)
			}
			return balErr(errInternal, "invalid bet state for rollback", "", 0)
		}
		return balOK(req.Username, lastBal)
	})
}

// ---- Cancel ---------------------------------------------------------------------------------------

// Cancel voids a bet (IsCancelAll: every bet of the TransferCode) and refunds the stake. A settled one is rolled back first.
func Cancel(ctx context.Context, sc *svc.ServiceContext, _ *types.Win568Req) any {
	var req cancelReq
	c, deny := start(ctx, sc, &req, func(r *cancelReq) string { return r.CompanyKey }, denyBal)
	if deny != nil {
		return deny
	}
	if req.Username == "" || req.TransferCode == "" {
		return balErr(errSystem, "invalid parameter", "", 0)
	}
	if !req.IsCancelAll && req.TransactionId == "" {
		return balErr(errBetNotExist, "bet not exists", "", 0)
	}
	targets := func(ctx context.Context) []*orders.Info {
		if req.IsCancelAll {
			return c.betsUnderRound(ctx, req.Username, req.TransferCode)
		}
		if bo := c.bet(ctx, req.Username, betKey(req.TransferCode, req.TransactionId)); bo != nil {
			return []*orders.Info{bo}
		}
		return nil
	}
	if len(targets(ctx)) == 0 {
		return balErr(errBetNotExist, "bet not exists", "", 0)
	}
	return c.locked(req.Username, balErr(errInternal, "lock failed", "", 0), func(ctx context.Context) any {
		ts := targets(ctx)
		if len(ts) == 0 {
			return balErr(errBetNotExist, "bet not exists", "", 0)
		}
		allVoid := true
		for _, t := range ts {
			if c.marker(ctx, req.Username, "void_"+t.TransId) == nil {
				allVoid = false
				break
			}
		}
		if allVoid {
			return balErr(errAlreadyCanceled, "bet already canceled", req.Username, c.currentBalance(ctx, req.Username))
		}
		lastBal := c.currentBalance(ctx, req.Username)
		for _, t := range ts {
			key := t.TransId
			if c.marker(ctx, req.Username, "void_"+key) != nil {
				continue // already void within a partial cancel-all
			}
			// A settled leg (a settled bonus too: Amount is the credited amount) is rolled back first, so the stake refund
			// starts from the pre-settle balance.
			if s := c.marker(ctx, req.Username, "settle_"+key); s != nil {
				rolled, err := c.f.Rollback(ctx, walletflow.RollbackIn{
					VenCode: v568.Code, Username: req.Username, GameKey: t.GameKey, OrderKey: key, Category: 8, Amount: money.ToYuan(s.Amount),
				})
				if err != nil {
					logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] Cancel: rollback of the settle failed: %v", req.Username, key, err)
					continue
				}
				lastBal = rolled.Yuan
				c.remove(ctx, req.Username, "settle_"+key)
			}
			stake := money.ToYuan(t.Amount)
			cancelled, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: v568.Code, Username: req.Username, GameKey: t.GameKey, OrderKey: key, Refund: stake})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] Cancel failed: %v", req.Username, key, err)
				continue
			}
			lastBal = cancelled.Yuan
			c.saveMarker(ctx, req.Username, "void_"+key, "void", orders.StatusCancelled, t, money.ToMinor(stake), cancelled.Minor, walletLogID(cancelled.OrderID), req)
			c.remove(ctx, req.Username, "rb_"+key)
			c.dequeue(ctx, req.Username, key)
		}
		return balOK(req.Username, lastBal)
	})
}

// ---- Bonus ----------------------------------------------------------------------------------------

// Bonus credits a bonus as a zero-stake order that is opened and settled at once, so Cancel, Rollback and GetBetStatus treat it
// like any bet.
func Bonus(ctx context.Context, sc *svc.ServiceContext, _ *types.Win568Req) any {
	var req bonusReq
	c, deny := start(ctx, sc, &req, func(r *bonusReq) string { return r.CompanyKey }, denyBal)
	if deny != nil {
		return deny
	}
	if req.Username == "" || req.TransferCode == "" || req.Amount <= 0 {
		return balErr(errSystem, "invalid parameter", "", 0)
	}
	key := betKey(req.TransferCode, req.TransactionId)
	// the TransferCode is permanent for a Bonus: any record of it is a repeat, whatever its status
	replay := func(ctx context.Context) any {
		if c.bet(ctx, req.Username, key) != nil {
			return balErr(errDuplicateRef, "bet with same refno exists", req.Username, c.currentBalance(ctx, req.Username))
		}
		return nil
	}
	if r := replay(ctx); r != nil {
		return r
	}
	return c.locked(req.Username, balErr(errInternal, "lock failed", "", 0), func(ctx context.Context) any {
		if r := replay(ctx); r != nil {
			return r
		}
		gameKey := gameKeyFor(req.ProductType, req.GameType, req.NewGameType)
		created, err := c.f.Bet(ctx, walletflow.BetIn{
			VenCode: v568.Code, Username: req.Username, GameKey: gameKey, OrderKey: key, RoundNo: req.TransferCode, Amount: 0, At: parseTime(req.BonusTime),
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] Bonus create order failed: %v", req.Username, key, err)
			return balErr(errInternal, "bonus failed", "", 0)
		}
		c.f.Orders().Save(ctx, &orders.Info{
			TransId: key, OrderID: key, UserID: req.Username, RoundID: req.TransferCode, GameID: gameKey, GameKey: gameKey,
			Amount: 0, TransType: "bet", BalanceNew: created.Minor, IntTransId: c.sc.ID.String(), WalletLogId: walletLogID(created.OrderID),
			Status: orders.StatusOpen, CreateTime: time.Now(),
		}, req, nil, "")
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: v568.Code, Username: req.Username, GameKey: gameKey, OrderKey: key, Payout: req.Amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] Bonus settle failed: %v", req.Username, key, err)
			return balErr(errInternal, "bonus failed", "", 0)
		}
		c.saveMarker(ctx, req.Username, "settle_"+key, "settle", orders.StatusSettled, &orders.Info{RoundID: req.TransferCode, GameKey: gameKey},
			money.ToMinor(req.Amount), settled.Minor, walletLogID(settled.OrderID), req)
		return balOK(req.Username, settled.Yuan)
	})
}

// ---- GetBetStatus ---------------------------------------------------------------------------------

// GetBetStatus reports a bet as running, void or settled. It changes nothing.
func GetBetStatus(ctx context.Context, sc *svc.ServiceContext, _ *types.Win568Req) any {
	var req getBetStatusReq
	c, deny := start(ctx, sc, &req, func(r *getBetStatusReq) string { return r.CompanyKey }, func(code int, msg string) any {
		if code == errIPNotAllowed || code == errSystem {
			return statusErr("", "", code, msg)
		}
		return statusErr(req.TransferCode, req.TransactionId, code, msg)
	})
	if deny != nil {
		return deny
	}
	if req.Username == "" {
		// unlike every other call, GetBetStatus spells out ErrorCode 3 for this
		return statusErr(req.TransferCode, req.TransactionId, 3, "username empty")
	}
	if req.TransferCode == "" {
		return statusErr(req.TransferCode, req.TransactionId, errBetNotExist, "bet not exists")
	}
	key := betKey(req.TransferCode, req.TransactionId)
	bo := c.bet(ctx, req.Username, key)
	if bo == nil {
		return statusErr(req.TransferCode, req.TransactionId, errBetNotExist, "bet not exists")
	}
	// "running" also covers a bet with a live rb_ marker (rolled back, awaiting resettlement): it is running again, not void
	status := "running"
	winLoss := 0.0
	if c.marker(ctx, req.Username, "void_"+key) != nil {
		status = "void"
	} else if s := c.marker(ctx, req.Username, "settle_"+key); s != nil {
		status = "settled"
		winLoss = money.ToYuan(s.Amount)
	}
	return betStatusRsp{
		TransferCode: req.TransferCode, TransactionId: req.TransactionId, Status: status,
		WinLoss: round2(winLoss), Stake: round2(money.ToYuan(bo.Amount)), ErrorCode: errOK, ErrorMessage: "No Error",
	}
}

// ---- ReturnStake ----------------------------------------------------------------------------------

// ReturnStake lowers the stake of a running bet to CurrentStake and gives the difference back, the bet staying open.
func ReturnStake(ctx context.Context, sc *svc.ServiceContext, _ *types.Win568Req) any {
	var req returnStakeReq
	c, deny := start(ctx, sc, &req, func(r *returnStakeReq) string { return r.CompanyKey }, denyBal)
	if deny != nil {
		return deny
	}
	if req.Username == "" || req.TransferCode == "" || req.CurrentStake < 0 {
		return balErr(errSystem, "invalid parameter", "", 0)
	}
	return c.locked(req.Username, balErr(errInternal, "lock failed", "", 0), func(ctx context.Context) any {
		bets := c.resolveBets(ctx, req.Username, req.TransferCode, req.TransactionId)
		if len(bets) == 0 {
			return balErr(errBetNotExist, "bet not exists", "", 0)
		}
		bet := bets[0]
		key := bet.TransId
		bal := c.currentBalance(ctx, req.Username)
		// void and settled before duplicate and over-stake, the precedence Settle uses
		if c.marker(ctx, req.Username, "void_"+key) != nil {
			return balErr(errAlreadyCanceled, "bet already canceled", req.Username, bal)
		}
		if c.marker(ctx, req.Username, "settle_"+key) != nil {
			return balErr(errAlreadySettled, "bet already settled", req.Username, bal)
		}
		stake := money.ToYuan(bet.Amount)
		switch {
		case req.CurrentStake == stake:
			// already returned to this stake: a duplicate ReturnStake, not a change
			return balErr(errDuplicateRef, "bet with same refno exists", req.Username, bal)
		case req.CurrentStake > stake:
			return balErr(errInternal, "current stake must not exceed existing stake", req.Username, bal)
		}
		// the extra amount is negative here: the wallet gives the difference back
		appended, err := c.f.Append(ctx, walletflow.AppendIn{
			VenCode: v568.Code, Username: req.Username, GameKey: bet.GameKey, OrderKey: key, RoundNo: req.TransferCode,
			Extra: req.CurrentStake - stake, At: parseTime(req.ReturnStakeTime),
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] ReturnStake failed: %v", req.Username, key, err)
			return balErr(errInternal, "return stake failed", req.Username, bal)
		}
		bet.Amount = money.ToMinor(req.CurrentStake)
		bet.BalanceNew = appended.Minor
		if err := c.f.Orders().Update(ctx, bet); err != nil {
			logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] update order after ReturnStake failed: %v", req.Username, key, err)
		}
		return balOK(req.Username, appended.Yuan)
	})
}

// enqueue queues a bet whose Settle or Cancel is awaited, for the sweeper. A failure is logged, never answered.
func (c *call) enqueue(ctx context.Context, account, key string) {
	if c.sc.Win568Queue == nil {
		return
	}
	if err := c.sc.Win568Queue.Enqueue(ctx, account, key); err != nil {
		logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] queueing the bet for settlement failed: %v", account, key, err)
	}
}

// dequeue takes a bet out of the sweeper's queue: it was settled or cancelled.
func (c *call) dequeue(ctx context.Context, account, key string) {
	if c.sc.Win568Queue == nil {
		return
	}
	if err := c.sc.Win568Queue.Dequeue(ctx, account, key); err != nil {
		logx.WithContext(ctx).Errorf("[cb|win568|u=%s|k=%s] taking the bet out of the settlement queue failed: %v", account, key, err)
	}
}
