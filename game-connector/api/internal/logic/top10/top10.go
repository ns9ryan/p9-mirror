// Package top10 holds the logic behind TOP 10's seamless wallet callbacks: getBalance, bet, settle, cancel, betNSettle,
// cancelBetNSettle, transferIn, transferOut, freegame, roundresult, batchBet, batchSettle, batchCancel and gift.
//
// Success is HTTP 200 {playerId, currencyId, balance, time}; a failure is an HTTP status with {errors:[message]}. TOP 10 reuses
// betId (and txId, orderId) across bet, settle and cancel, with no transaction id of its own per callback, so each operation
// records itself under "<id>|<op>"; a repeat is answered with the balance its first answer left.
package top10

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/orders"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vt "oa.98ent.com/p9/game-connector/pkg/vendors/top10"

	"github.com/zeromicro/go-zero/core/logx"
)

type balanceResp struct {
	PlayerID   string  `json:"playerId"`
	CurrencyID string  `json:"currencyId"`
	Balance    float64 `json:"balance"`
	Time       int64   `json:"time"`
}

type errorResp struct {
	Errors []string `json:"errors"`
}

type roundResultResp struct {
	Success bool  `json:"success"`
	Time    int64 `json:"time"`
}

func refuse(status int, msg string) vendorhttp.Status {
	return vendorhttp.Status{Code: status, Body: errorResp{Errors: []string{msg}}}
}

// BadBody is what a body that is not JSON gets.
var BadBody any = refuse(http.StatusBadRequest, "invalid request")

func reply(player, ccy string, balance float64) balanceResp {
	return balanceResp{PlayerID: player, CurrencyID: ccy, Balance: balance, Time: time.Now().UnixMilli()}
}

// replyOrderErr reports a wallet order failure. A game id the catalog does not know is a client input error (400); anything else
// is a 500 with the caller's message.
func replyOrderErr(err error, fallback string) any {
	if err != nil && (strings.Contains(err.Error(), "game not found") || strings.Contains(err.Error(), "invalid game id")) {
		return refuse(http.StatusBadRequest, "invalid gameId")
	}
	return refuse(http.StatusInternalServerError, fallback)
}

// opTransID is the key an operation is recorded under.
func opTransID(id, op string) string { return id + "|" + op }

// amountsEqual compares two amounts with a small epsilon, absorbing the float rounding of the unit conversions.
func amountsEqual(a, b float64) bool { return math.Abs(a-b) < 0.0001 }

// async tracks the confirm-valid calls that run off the response path, so a test can wait for them.
var async sync.WaitGroup

// WaitAsync waits for the confirm-valid calls started so far (for tests).
func WaitAsync() { async.Wait() }

// call is one verified request.
type call struct {
	ctx context.Context
	sc  *svc.ServiceContext
	f   *walletflow.Flow
}

// start checks the sign of the call. A non-nil answer ends it.
func start(ctx context.Context, sc *svc.ServiceContext, operatorID string, timeMs int64, sign string) (*call, any) {
	cfg, err := vendorcfg.Load[vt.Config](ctx, sc.VendorCfg, vt.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|top10] config unavailable, request refused: %v", err)
		return nil, refuse(http.StatusBadRequest, "invalid sign")
	}
	if !cfg.SignOK(operatorID, timeMs, sign) {
		return nil, refuse(http.StatusBadRequest, "invalid sign")
	}
	return &call{ctx: ctx, sc: sc, f: sc.Flow}, nil
}

// player checks the fields every call about a player needs: a playerId, and a currency that is not nonsense (the settlement
// currency itself is resolved from the player's wallet, so this only guards against "" and "UNDEFINED").
func player(playerID, ccy string) any {
	if playerID == "" {
		return refuse(http.StatusBadRequest, "invalid playerId")
	}
	if ccy == "" || strings.EqualFold(ccy, "UNDEFINED") {
		return refuse(http.StatusBadRequest, "invalid currency")
	}
	return nil
}

// session checks playerSessionKey against the keys minted for the player at launch.
func (c *call) session(playerID, key string) any {
	if !c.sc.Top10Sessions.Valid(c.ctx, playerID, key) {
		return refuse(http.StatusUnauthorized, "invalid session")
	}
	return nil
}

// locked runs fn under the player's wallet lock.
func (c *call) locked(playerID string, fn func(ctx context.Context) any) any {
	var out any
	err := c.f.WithUser(c.ctx, walletflow.ParseUsername(playerID), func(ctx context.Context) error {
		out = fn(ctx)
		return nil
	})
	if err != nil {
		logx.WithContext(c.ctx).Errorf("[cb|top10|u=%s] lock failed: %v", playerID, err)
		return refuse(http.StatusInternalServerError, "lock timeout")
	}
	return out
}

func (c *call) seen(ctx context.Context, playerID, key string) *orders.Info {
	o, _ := c.f.Orders().ByTransID(ctx, playerID, key)
	return o
}

// replay answers a recorded operation with the balance its first answer left.
func replay(playerID, ccy string, o *orders.Info) balanceResp {
	return reply(playerID, ccy, money.ToYuan(o.BalanceNew))
}

// confirmAsync confirms the valid bet off the response path: its outcome is best effort (a failure is only logged), so it need
// not hold the answer up for a second wallet round trip.
func (c *call) confirmAsync(in walletflow.ConfirmIn) {
	ctx := context.WithoutCancel(c.ctx)
	async.Add(1)
	go func() {
		defer async.Done()
		if err := c.f.ConfirmValid(ctx, in); err != nil {
			logx.WithContext(ctx).Infof("[cb|top10|u=%s|k=%s] confirm valid failed betId=%s (ignored): %v", in.Username, in.OrderKey, in.OrderKey, err)
		}
	}()
}

// save records an operation.
func (c *call) save(ctx context.Context, o *orders.Info, req any) {
	o.IntTransId = c.sc.ID.String()
	o.CreateTime, o.UpdateTime = time.Now(), time.Now()
	c.f.Orders().Save(ctx, o, req, nil, "")
}

// Balance is 4.1: the player's balance.
func Balance(ctx context.Context, sc *svc.ServiceContext, req *types.Top10BalanceReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	if d := c.session(req.PlayerId, req.PlayerSessionKey); d != nil {
		return d
	}
	bal, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|top10|u=%s] balance failed: %v", req.PlayerId, err)
		return refuse(http.StatusBadRequest, "player not found")
	}
	return reply(req.PlayerId, req.CurrencyId, bal.Yuan)
}

// Bet is 4.2: the stake.
func Bet(ctx context.Context, sc *svc.ServiceContext, req *types.Top10BetReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	if d := c.session(req.PlayerId, req.PlayerSessionKey); d != nil {
		return d
	}
	if req.Amount < 0 {
		return refuse(http.StatusBadRequest, "invalid amount")
	}
	key := opTransID(req.BetId, "bet")
	if o := c.seen(ctx, req.PlayerId, key); o != nil {
		return replay(req.PlayerId, req.CurrencyId, o)
	}
	bal, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId)
	if err != nil {
		return refuse(http.StatusBadRequest, "player not found")
	}
	if bal.Yuan < req.Amount {
		return refuse(452, "insufficient balance")
	}
	game := vt.MapGameID(req.GameId)
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		if o := c.seen(ctx, req.PlayerId, key); o != nil {
			return replay(req.PlayerId, req.CurrencyId, o)
		}
		created, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, RoundNo: req.RoundId, Currency: req.CurrencyId, Amount: req.Amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] bet create order failed: %v", req.PlayerId, req.BetId, err)
			return replyOrderErr(err, "bet failed")
		}
		c.save(ctx, &orders.Info{
			TransId: key, OrderID: req.BetId, RoundID: req.RoundId, UserID: req.PlayerId, GameID: game, GameKey: game, Amount: money.ToMinor(req.Amount),
			Currency: req.CurrencyId, TransType: "bet", Balance: bal.Minor, BalanceNew: created.Minor, WalletLogId: strconv.FormatInt(created.OrderID, 10),
			Status: orders.StatusOpen,
		}, req)
		return reply(req.PlayerId, req.CurrencyId, created.Yuan)
	})
}

// Settle is 4.3: the payout. A type 6 settle is a promo or bonus with no bet before it: it is a zero-stake bet.
func Settle(ctx context.Context, sc *svc.ServiceContext, req *types.Top10SettleReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	if req.Amount < 0 {
		return refuse(http.StatusBadRequest, "invalid amount")
	}
	if _, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId); err != nil {
		return refuse(http.StatusBadRequest, "invalid playerId")
	}
	key := opTransID(req.BetId, "settle")
	if o := c.seen(ctx, req.PlayerId, key); o != nil {
		return replay(req.PlayerId, req.CurrencyId, o)
	}
	bet := c.seen(ctx, req.PlayerId, opTransID(req.BetId, "bet"))
	if bet == nil && req.Type != 6 {
		return refuse(454, "bet not found")
	}
	game := vt.MapGameID(req.GameId)
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		if o := c.seen(ctx, req.PlayerId, key); o != nil {
			return replay(req.PlayerId, req.CurrencyId, o)
		}
		b := bet
		if b == nil {
			if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, RoundNo: req.BetId, Currency: req.CurrencyId}); err != nil {
				logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] settle create order (type 6) failed: %v", req.PlayerId, req.BetId, err)
				return replyOrderErr(err, "settle failed")
			}
			b = &orders.Info{RoundID: req.BetId, GameID: game, GameKey: game}
		}
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{
			VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, Currency: req.CurrencyId, Payout: req.Amount, Valid: req.ValidBet, UpdateValid: true,
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] settle failed: %v", req.PlayerId, req.BetId, err)
			return replyOrderErr(err, "settle failed")
		}
		c.confirmAsync(walletflow.ConfirmIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, Valid: req.ValidBet})
		c.save(ctx, &orders.Info{
			TransId: key, OrderID: req.BetId, RoundID: b.RoundID, UserID: req.PlayerId, GameID: game, GameKey: game, Amount: money.ToMinor(req.Amount),
			Currency: req.CurrencyId, TransType: "settle", BalanceNew: settled.Minor, LastIntTransId: b.IntTransId,
			WalletLogId: strconv.FormatInt(settled.OrderID, 10), Status: orders.StatusSettled,
		}, req)
		return reply(req.PlayerId, req.CurrencyId, settled.Yuan)
	})
}

// Cancel is 4.4: cancels a bet; the amount must be the bet's.
func Cancel(ctx context.Context, sc *svc.ServiceContext, req *types.Top10CancelReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	key := opTransID(req.BetId, "cancel")
	if o := c.seen(ctx, req.PlayerId, key); o != nil {
		return replay(req.PlayerId, req.CurrencyId, o)
	}
	bet := c.seen(ctx, req.PlayerId, opTransID(req.BetId, "bet"))
	if bet == nil {
		return refuse(454, "bet not found")
	}
	if !amountsEqual(req.Amount, money.ToYuan(bet.Amount)) {
		return refuse(http.StatusBadRequest, "amount mismatch")
	}
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		if o := c.seen(ctx, req.PlayerId, key); o != nil {
			return replay(req.PlayerId, req.CurrencyId, o)
		}
		cancelled, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: bet.GameKey, OrderKey: req.BetId, Currency: req.CurrencyId, Refund: req.Amount})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] cancel failed: %v", req.PlayerId, req.BetId, err)
			return refuse(455, "unable to cancel")
		}
		c.save(ctx, &orders.Info{
			TransId: key, OrderID: req.BetId, RoundID: bet.RoundID, UserID: req.PlayerId, GameID: bet.GameID, GameKey: bet.GameKey, Amount: money.ToMinor(req.Amount),
			Currency: req.CurrencyId, TransType: "cancel", BalanceNew: cancelled.Minor, LastIntTransId: bet.IntTransId,
			WalletLogId: strconv.FormatInt(cancelled.OrderID, 10), Status: orders.StatusCancelled,
		}, req)
		return reply(req.PlayerId, req.CurrencyId, cancelled.Yuan)
	})
}

// BetNSettle is 4.5: a bet and its settle in one call.
func BetNSettle(ctx context.Context, sc *svc.ServiceContext, req *types.Top10BetNSettleReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	if d := c.session(req.PlayerId, req.PlayerSessionKey); d != nil {
		return d
	}
	if req.Bet < 0 || req.Payout < 0 {
		return refuse(http.StatusBadRequest, "invalid amount")
	}
	key := opTransID(req.BetId, "betnsettle")
	if o := c.seen(ctx, req.PlayerId, key); o != nil {
		return replay(req.PlayerId, req.CurrencyId, o)
	}
	bal, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId)
	if err != nil {
		return refuse(http.StatusBadRequest, "player not found")
	}
	if bal.Yuan < req.Bet {
		return refuse(452, "insufficient balance")
	}
	game := vt.MapGameID(req.GameId)
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		if o := c.seen(ctx, req.PlayerId, key); o != nil {
			return replay(req.PlayerId, req.CurrencyId, o)
		}
		if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, RoundNo: req.BetId, Currency: req.CurrencyId, Amount: req.Bet}); err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] betNSettle create order failed: %v", req.PlayerId, req.BetId, err)
			return replyOrderErr(err, "bet failed")
		}
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{
			VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, Currency: req.CurrencyId, Payout: req.Payout, Valid: req.ValidBet, UpdateValid: true,
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] betNSettle settle failed: %v", req.PlayerId, req.BetId, err)
			return replyOrderErr(err, "settle failed")
		}
		c.confirmAsync(walletflow.ConfirmIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, Valid: req.ValidBet})
		// the amount is the stake, not the net, so cancelBetNSettle can recover both the stake (Amount) and the payout
		// (BalanceNew - Balance + Amount) from this one record
		c.save(ctx, &orders.Info{
			TransId: key, OrderID: req.BetId, RoundID: req.BetId, UserID: req.PlayerId, GameID: game, GameKey: game, Amount: money.ToMinor(req.Bet),
			Currency: req.CurrencyId, TransType: "settle", Balance: bal.Minor, BalanceNew: settled.Minor, WalletLogId: strconv.FormatInt(settled.OrderID, 10),
			Status: orders.StatusSettled,
		}, req)
		return reply(req.PlayerId, req.CurrencyId, settled.Yuan)
	})
}

// CancelBetNSettle is 4.6. An order never settled needs only its stake refunded; one that was settled has the payout rolled back
// first, then the stake refunded.
func CancelBetNSettle(ctx context.Context, sc *svc.ServiceContext, req *types.Top10CancelReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	if _, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId); err != nil {
		return refuse(http.StatusBadRequest, "invalid playerId")
	}
	key := opTransID(req.BetId, "cancelbns")
	if o := c.seen(ctx, req.PlayerId, key); o != nil {
		return replay(req.PlayerId, req.CurrencyId, o)
	}
	orig := c.seen(ctx, req.PlayerId, opTransID(req.BetId, "betnsettle"))
	if orig == nil {
		return refuse(454, "bet not found")
	}
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		if o := c.seen(ctx, req.PlayerId, key); o != nil {
			return replay(req.PlayerId, req.CurrencyId, o)
		}
		stake := money.ToYuan(orig.Amount)
		payout := money.ToYuan(orig.BalanceNew-orig.Balance) + stake
		if !amountsEqual(math.Abs(req.Amount), stake) {
			return refuse(http.StatusBadRequest, "amount mismatch")
		}
		if orig.Status == orders.StatusSettled {
			if _, err := c.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: orig.GameKey, OrderKey: req.BetId, Currency: req.CurrencyId, Amount: payout}); err != nil {
				logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] cancelBetNSettle rollback failed: %v", req.PlayerId, req.BetId, err)
				return refuse(455, "unable to cancel")
			}
		}
		cancelled, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: orig.GameKey, OrderKey: req.BetId, Currency: req.CurrencyId, Refund: stake})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] cancelBetNSettle cancel failed: %v", req.PlayerId, req.BetId, err)
			return refuse(455, "unable to cancel")
		}
		c.save(ctx, &orders.Info{
			TransId: key, OrderID: req.BetId, RoundID: orig.RoundID, UserID: req.PlayerId, GameID: orig.GameID, GameKey: orig.GameKey, Amount: money.ToMinor(req.Amount),
			Currency: req.CurrencyId, TransType: "cancel", BalanceNew: cancelled.Minor, LastIntTransId: orig.IntTransId,
			WalletLogId: strconv.FormatInt(cancelled.OrderID, 10), Status: orders.StatusCancelled,
		}, req)
		return reply(req.PlayerId, req.CurrencyId, cancelled.Yuan)
	})
}

// TransferIn is 4.7 (fish games, no turnover of their own: the transferred stake is the whole valid bet).
func TransferIn(ctx context.Context, sc *svc.ServiceContext, req *types.Top10TransferReq) any {
	return transfer(ctx, sc, req, "in")
}

// TransferOut is 4.8.
func TransferOut(ctx context.Context, sc *svc.ServiceContext, req *types.Top10TransferReq) any {
	return transfer(ctx, sc, req, "out")
}

func transfer(ctx context.Context, sc *svc.ServiceContext, req *types.Top10TransferReq, direction string) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	if d := c.session(req.PlayerId, req.PlayerSessionKey); d != nil {
		return d
	}
	key := opTransID(req.TxId, direction)
	if o := c.seen(ctx, req.PlayerId, key); o != nil {
		return replay(req.PlayerId, req.CurrencyId, o)
	}
	bal, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId)
	if err != nil {
		return refuse(http.StatusBadRequest, "player not found")
	}
	if direction == "in" && bal.Yuan < req.Amount {
		return refuse(452, "insufficient balance")
	}
	game := vt.MapGameID(req.GameId)
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		if o := c.seen(ctx, req.PlayerId, key); o != nil {
			return replay(req.PlayerId, req.CurrencyId, o)
		}
		var after *walletflow.Balance
		if direction == "in" {
			if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.TxId, RoundNo: req.TxId, Currency: req.CurrencyId, Amount: req.Amount}); err != nil {
				logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] transferIn create order failed: %v", req.PlayerId, req.TxId, err)
				return replyOrderErr(err, "transfer failed")
			}
			after, err = c.f.Settle(ctx, walletflow.SettleIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.TxId, Currency: req.CurrencyId, Payout: 0, Valid: req.Amount, UpdateValid: true})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] transferIn settle failed: %v", req.PlayerId, req.TxId, err)
				return replyOrderErr(err, "transfer failed")
			}
		} else {
			after, err = c.f.Direct(ctx, walletflow.DirectIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.TxId, RoundNo: req.TxId, Currency: req.CurrencyId, Amount: req.Amount})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] transferOut failed: %v", req.PlayerId, req.TxId, err)
				return replyOrderErr(err, "transfer failed")
			}
		}
		c.confirmAsync(walletflow.ConfirmIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.TxId, Valid: req.Amount})
		c.save(ctx, &orders.Info{
			TransId: key, OrderID: req.TxId, RoundID: req.TxId, UserID: req.PlayerId, GameID: game, GameKey: game, Amount: money.ToMinor(req.Amount),
			Currency: req.CurrencyId, TransType: "transfer_" + direction, Balance: bal.Minor, BalanceNew: after.Minor, WalletLogId: strconv.FormatInt(after.OrderID, 10),
			Status: orders.StatusSettled,
		}, req)
		return reply(req.PlayerId, req.CurrencyId, after.Yuan)
	})
}

// FreeGame is 4.9: a bet and its settle in one call, with no stake check beyond the player existing (the stakes of free rounds
// are typically the vendor's).
func FreeGame(ctx context.Context, sc *svc.ServiceContext, req *types.Top10FreeGameReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	if req.Bet < 0 || req.Payout < 0 {
		return refuse(http.StatusBadRequest, "invalid amount")
	}
	key := opTransID(req.BetId, "freegame")
	if o := c.seen(ctx, req.PlayerId, key); o != nil {
		return replay(req.PlayerId, req.CurrencyId, o)
	}
	bal, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId)
	if err != nil {
		return refuse(http.StatusBadRequest, "player not found")
	}
	game := vt.MapGameID(req.GameId)
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		if o := c.seen(ctx, req.PlayerId, key); o != nil {
			return replay(req.PlayerId, req.CurrencyId, o)
		}
		if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, RoundNo: req.BetId, Currency: req.CurrencyId, Amount: req.Bet}); err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] freegame create order failed: %v", req.PlayerId, req.BetId, err)
			return replyOrderErr(err, "bet failed")
		}
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, Currency: req.CurrencyId, Payout: req.Payout, Valid: req.ValidBet, UpdateValid: true})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] freegame settle failed: %v", req.PlayerId, req.BetId, err)
			return replyOrderErr(err, "settle failed")
		}
		c.confirmAsync(walletflow.ConfirmIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: req.BetId, Valid: req.ValidBet})
		c.save(ctx, &orders.Info{
			TransId: key, OrderID: req.BetId, RoundID: req.BetId, UserID: req.PlayerId, GameID: game, GameKey: game, Amount: money.ToMinor(req.Bet),
			Currency: req.CurrencyId, TransType: "freegame", Balance: bal.Minor, BalanceNew: settled.Minor, WalletLogId: strconv.FormatInt(settled.OrderID, 10),
			Status: orders.StatusSettled,
		}, req)
		return reply(req.PlayerId, req.CurrencyId, settled.Yuan)
	})
}

// RoundResult is 4.10: no player or balance is involved, the call is only acknowledged for audit and reconciliation.
func RoundResult(ctx context.Context, sc *svc.ServiceContext, req *types.Top10RoundResultReq) any {
	if _, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign); deny != nil {
		return deny
	}
	var details struct {
		Details json.RawMessage `json:"details"`
	}
	_ = json.Unmarshal(vendorhttp.Body(ctx), &details)
	logx.WithContext(ctx).Infof("[cb|top10|k=%s] roundresult gameId=%s roundId=%s details=%s", req.RoundId, req.GameId, req.RoundId, details.Details)
	return roundResultResp{Success: true, Time: time.Now().UnixMilli()}
}

// snapshot is one request's view of a player's order list, so the loops of a batch share one read instead of each item paying
// for its own lookup; a miss falls back to the full lookup (which reaches the audit table too).
type snapshot struct {
	c      *call
	ctx    context.Context
	player string
	byKey  map[string]*orders.Info
}

func (c *call) snapshot(ctx context.Context, playerID string) *snapshot {
	list, _ := c.f.Orders().List(ctx, playerID)
	m := make(map[string]*orders.Info, len(list))
	for i := len(list) - 1; i >= 0; i-- { // newest last, so the newest record of a key wins
		if list[i] != nil {
			m[list[i].TransId] = list[i]
		}
	}
	return &snapshot{c: c, ctx: ctx, player: playerID, byKey: m}
}

func (s *snapshot) get(key string) *orders.Info {
	if o := s.byKey[key]; o != nil {
		return o
	}
	return s.c.seen(s.ctx, s.player, key)
}

// BatchBet is 4.11. The items run in order under one lock; a bet already placed is skipped, and an item that fails is logged
// and skipped, not a reason to abandon the batch. The batch is refused as a whole when a game id does not resolve or the stakes
// of the bets not placed yet exceed the balance.
func BatchBet(ctx context.Context, sc *svc.ServiceContext, req *types.Top10BatchBetReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	if d := c.session(req.PlayerId, req.PlayerSessionKey); d != nil {
		return d
	}
	for _, item := range req.Bets {
		if item.Amount < 0 {
			return refuse(http.StatusBadRequest, "invalid amount")
		}
	}
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		bal, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId)
		if err != nil {
			return refuse(http.StatusBadRequest, "player not found")
		}
		current := bal.Yuan
		snap := c.snapshot(ctx, req.PlayerId)
		var totalStake float64
		for _, item := range req.Bets {
			if snap.get(opTransID(item.BetId, "bet")) != nil {
				continue
			}
			if err := c.sc.Catalog.ValidateGame(ctx, vt.MapGameID(item.GameId)); err != nil {
				return refuse(http.StatusBadRequest, "invalid gameId")
			}
			totalStake += item.Amount
		}
		if current < totalStake {
			return refuse(452, "insufficient balance")
		}
		for _, item := range req.Bets {
			key := opTransID(item.BetId, "bet")
			if o := snap.get(key); o != nil {
				current = money.ToYuan(o.BalanceNew)
				continue
			}
			game := vt.MapGameID(item.GameId)
			created, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: item.BetId, RoundNo: item.RoundId, Currency: req.CurrencyId, Amount: item.Amount})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] batchBet create order failed betId=%s: %v", req.PlayerId, item.BetId, item.BetId, err)
				continue
			}
			c.save(ctx, &orders.Info{
				TransId: key, OrderID: item.BetId, RoundID: item.RoundId, UserID: req.PlayerId, GameID: game, GameKey: game, Amount: money.ToMinor(item.Amount),
				Currency: req.CurrencyId, TransType: "bet", Balance: money.ToMinor(current), BalanceNew: created.Minor, WalletLogId: strconv.FormatInt(created.OrderID, 10),
				Status: orders.StatusOpen,
			}, item)
			current = created.Yuan
		}
		return reply(req.PlayerId, req.CurrencyId, current)
	})
}

// BatchSettle is 4.12. The batch is refused as a whole when a bet is unknown or a game id does not resolve; an item that then
// fails is skipped.
func BatchSettle(ctx context.Context, sc *svc.ServiceContext, req *types.Top10BatchSettleReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	for _, item := range req.Bets {
		if item.Amount < 0 {
			return refuse(http.StatusBadRequest, "invalid amount")
		}
	}
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		bal, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId)
		if err != nil {
			return refuse(http.StatusBadRequest, "player not found")
		}
		current := bal.Yuan
		snap := c.snapshot(ctx, req.PlayerId)
		for _, item := range req.Bets {
			if snap.get(opTransID(item.BetId, "settle")) != nil {
				continue
			}
			if snap.get(opTransID(item.BetId, "bet")) == nil {
				return refuse(454, "bet not found")
			}
			if err := c.sc.Catalog.ValidateGame(ctx, vt.MapGameID(item.GameId)); err != nil {
				return refuse(http.StatusBadRequest, "invalid gameId")
			}
		}
		for _, item := range req.Bets {
			key := opTransID(item.BetId, "settle")
			if o := snap.get(key); o != nil {
				current = money.ToYuan(o.BalanceNew)
				continue
			}
			bet := snap.get(opTransID(item.BetId, "bet"))
			game := vt.MapGameID(item.GameId)
			settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: item.BetId, Currency: req.CurrencyId, Payout: item.Amount, Valid: item.ValidBet, UpdateValid: true})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] batchSettle settle failed betId=%s: %v", req.PlayerId, item.BetId, item.BetId, err)
				continue
			}
			c.confirmAsync(walletflow.ConfirmIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: game, OrderKey: item.BetId, Valid: item.ValidBet})
			c.save(ctx, &orders.Info{
				TransId: key, OrderID: item.BetId, RoundID: bet.RoundID, UserID: req.PlayerId, GameID: game, GameKey: game, Amount: money.ToMinor(item.Amount),
				Currency: req.CurrencyId, TransType: "settle", BalanceNew: settled.Minor, LastIntTransId: bet.IntTransId,
				WalletLogId: strconv.FormatInt(settled.OrderID, 10), Status: orders.StatusSettled,
			}, item)
			current = settled.Yuan
		}
		return reply(req.PlayerId, req.CurrencyId, current)
	})
}

// BatchCancel is 4.13. The batch is refused as a whole when a bet is unknown or an amount is not the bet's; an item that then
// fails is skipped.
func BatchCancel(ctx context.Context, sc *svc.ServiceContext, req *types.Top10BatchCancelReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	for _, item := range req.Bets {
		if item.Amount < 0 {
			return refuse(http.StatusBadRequest, "invalid amount")
		}
	}
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		bal, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId)
		if err != nil {
			return refuse(http.StatusBadRequest, "player not found")
		}
		current := bal.Yuan
		snap := c.snapshot(ctx, req.PlayerId)
		for _, item := range req.Bets {
			if snap.get(opTransID(item.BetId, "cancel")) != nil {
				continue
			}
			bet := snap.get(opTransID(item.BetId, "bet"))
			if bet == nil {
				return refuse(454, "bet not found")
			}
			if !amountsEqual(item.Amount, money.ToYuan(bet.Amount)) {
				return refuse(http.StatusBadRequest, "amount mismatch")
			}
		}
		for _, item := range req.Bets {
			key := opTransID(item.BetId, "cancel")
			if o := snap.get(key); o != nil {
				current = money.ToYuan(o.BalanceNew)
				continue
			}
			bet := snap.get(opTransID(item.BetId, "bet"))
			cancelled, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: bet.GameKey, OrderKey: item.BetId, Currency: req.CurrencyId, Refund: item.Amount})
			if err != nil {
				logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] batchCancel cancel failed betId=%s: %v", req.PlayerId, item.BetId, item.BetId, err)
				continue
			}
			c.save(ctx, &orders.Info{
				TransId: key, OrderID: item.BetId, RoundID: bet.RoundID, UserID: req.PlayerId, GameID: bet.GameID, GameKey: bet.GameKey, Amount: money.ToMinor(item.Amount),
				Currency: req.CurrencyId, TransType: "cancel", BalanceNew: cancelled.Minor, LastIntTransId: bet.IntTransId,
				WalletLogId: strconv.FormatInt(cancelled.OrderID, 10), Status: orders.StatusCancelled,
			}, item)
			current = cancelled.Yuan
		}
		return reply(req.PlayerId, req.CurrencyId, current)
	})
}

// Gift is 4.14: a tip to a dealer or streamer, a plain debit (the shape of transferIn).
func Gift(ctx context.Context, sc *svc.ServiceContext, req *types.Top10GiftReq) any {
	c, deny := start(ctx, sc, req.OperatorId, req.Time, req.Sign)
	if deny != nil {
		return deny
	}
	if d := player(req.PlayerId, req.CurrencyId); d != nil {
		return d
	}
	key := opTransID(req.OrderId, "gift")
	if o := c.seen(ctx, req.PlayerId, key); o != nil {
		return replay(req.PlayerId, req.CurrencyId, o)
	}
	bal, err := c.f.BalanceOf(ctx, vt.Code, req.PlayerId, req.CurrencyId)
	if err != nil {
		return refuse(http.StatusBadRequest, "player not found")
	}
	if bal.Yuan < req.Amount {
		return refuse(452, "insufficient balance")
	}
	return c.locked(req.PlayerId, func(ctx context.Context) any {
		if o := c.seen(ctx, req.PlayerId, key); o != nil {
			return replay(req.PlayerId, req.CurrencyId, o)
		}
		if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: vt.GiftGameKey, OrderKey: req.OrderId, RoundNo: req.OrderId, Currency: req.CurrencyId, Amount: req.Amount}); err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] gift create order failed: %v", req.PlayerId, req.OrderId, err)
			return replyOrderErr(err, "gift failed")
		}
		settled, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vt.Code, Username: req.PlayerId, GameKey: vt.GiftGameKey, OrderKey: req.OrderId, Currency: req.CurrencyId, Payout: 0})
		if err != nil {
			logx.WithContext(ctx).Errorf("[cb|top10|u=%s|k=%s] gift settle failed: %v", req.PlayerId, req.OrderId, err)
			return replyOrderErr(err, "gift failed")
		}
		c.save(ctx, &orders.Info{
			TransId: key, OrderID: req.OrderId, RoundID: req.OrderId, UserID: req.PlayerId, GameID: vt.GiftGameKey, GameKey: vt.GiftGameKey, Amount: money.ToMinor(req.Amount),
			Currency: req.CurrencyId, TransType: "gift", Balance: bal.Minor, BalanceNew: settled.Minor, WalletLogId: strconv.FormatInt(settled.OrderID, 10),
			Status: orders.StatusSettled,
		}, req)
		return reply(req.PlayerId, req.CurrencyId, settled.Yuan)
	})
}
