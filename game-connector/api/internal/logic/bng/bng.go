// Package bng holds the logic behind BNG's seamless wallet: login, getbalance, transaction, rollback and logout, all
// sent to one endpoint and told apart by the body's "name".
//
// A game round (round_id) is one wallet order: the first bet opens it, later bets are added to it, the first win settles
// it and later wins resettle it. What the wallet has done for a round is kept in Redis (vendors/bng.Round), which also
// remembers each command's uid, so a command BNG repeats is answered with what it got the first time.
package bng

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/wallet"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vbng "oa.98ent.com/p9/game-connector/pkg/vendors/bng"

	"github.com/zeromicro/go-zero/core/logx"
)

type envelope struct {
	Name    string          `json:"name"`
	UID     string          `json:"uid"`
	Token   string          `json:"token"`
	GameID  string          `json:"game_id"`
	CAt     string          `json:"c_at"`
	Args    json.RawMessage `json:"args"`
	Session string          `json:"session"`
}

type player struct {
	ID       string `json:"id"`
	Currency string `json:"currency"`
}

type txnArgs struct {
	Bet     *string         `json:"bet"` // decimal string or null
	Win     *string         `json:"win"`
	RoundID json.Number     `json:"round_id"`
	Bonus   json.RawMessage `json:"bonus"` // null unless a bonus transaction
	Player  player          `json:"player"`
}

type rollbackArgs struct {
	TransactionUID string      `json:"transaction_uid"`
	RoundID        json.Number `json:"round_id"`
	Player         player      `json:"player"`
}

type balanceArgs struct {
	Player player `json:"player"`
}

type bngBalance struct {
	Value   string `json:"value"`
	Version int64  `json:"version"`
}

type bngErr struct {
	Code string `json:"code"`
}

type rspPlayer struct {
	ID       string `json:"id"`
	Brand    string `json:"brand"`
	Currency string `json:"currency"`
	Mode     string `json:"mode"`
	IsTest   bool   `json:"is_test"`
}

type loginRsp struct {
	UID     string      `json:"uid"`
	Player  *rspPlayer  `json:"player,omitempty"`
	Balance *bngBalance `json:"balance,omitempty"`
	Error   *bngErr     `json:"error,omitempty"`
}

type balanceRsp struct {
	UID     string      `json:"uid"`
	Balance *bngBalance `json:"balance,omitempty"`
	Error   *bngErr     `json:"error,omitempty"`
}

type logoutRsp struct {
	UID string `json:"uid"`
}

// BadBody is what a request that cannot be read gets.
var BadBody any = vendorhttp.Raw{Code: http.StatusInternalServerError}

func status(code int) any { return vendorhttp.Raw{Code: code} }

func bal2(yuan float64) string {
	if yuan < 0 {
		yuan = 0
	}
	return strconv.FormatFloat(money.FloorBal(yuan, 2), 'f', 2, 64)
}

func parseDec(p *string) (float64, bool) {
	if p == nil {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(*p), 64)
	return f, err == nil
}

func parseCAt(s string) time.Time {
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(s)); err == nil {
		return t
	}
	return time.Now()
}

func roundKey(env *envelope, rid string) string {
	if rid == "" || rid == "0" {
		return env.UID
	}
	return rid
}

type call struct {
	sc  *svc.ServiceContext
	f   *walletflow.Flow
	cfg vbng.Config
	env envelope
}

// json answers with a JSON body, signed when a key is configured. A successful answer to anything but getbalance is
// kept for a repeat of the uid.
func (c *call) json(ctx context.Context, code int, v any) any {
	out, _ := json.Marshal(v)
	if code == http.StatusOK && c.env.Name != "getbalance" {
		c.sc.BNG.SaveReplay(ctx, c.env.UID, out)
	}
	return c.raw(out)
}

func (c *call) raw(body []byte) any {
	r := vendorhttp.Raw{Code: http.StatusOK, ContentType: "application/json; charset=utf-8", Body: body}
	if c.cfg.WalletSignKey != "" {
		r.Header = map[string]string{"Security-Hash": c.cfg.Hash(body)}
	}
	return r
}

// Seamless is the one endpoint.
func Seamless(ctx context.Context, sc *svc.ServiceContext, _ *types.BngReq) any {
	cfg, err := vendorcfg.Load[vbng.Config](ctx, sc.VendorCfg, vbng.Code)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|bng] no config: %v", err)
		return status(http.StatusInternalServerError)
	}
	if !cfg.IPAllowed(middleware.IPFrom(ctx)) {
		return status(http.StatusForbidden)
	}
	body := vendorhttp.Body(ctx)
	if !cfg.HashOK(body, vendorhttp.Header(ctx, "Security-Hash")) {
		return status(http.StatusForbidden)
	}
	c := &call{sc: sc, f: sc.Flow, cfg: cfg}
	if err := json.Unmarshal(body, &c.env); err != nil || c.env.Name == "" || c.env.UID == "" {
		return status(http.StatusInternalServerError)
	}
	if c.env.Name != "getbalance" {
		if cached, ok := sc.BNG.Replay(ctx, c.env.UID); ok {
			return c.raw(cached)
		}
	}
	switch c.env.Name {
	case "login":
		return c.login(ctx)
	case "transaction":
		return c.transaction(ctx)
	case "getbalance":
		return c.getBalance(ctx)
	case "rollback":
		return c.rollback(ctx)
	case "logout":
		return c.json(ctx, http.StatusOK, logoutRsp{UID: c.env.UID})
	}
	logx.WithContext(ctx).Errorf("[cb|bng] unknown command uid=%s name=%q", c.env.UID, c.env.Name)
	return status(http.StatusInternalServerError)
}

func (c *call) balance(ctx context.Context, account string) (float64, error) {
	b, err := c.f.BalanceOf(ctx, vbng.Code, account, "USD")
	if err != nil || b.Code != int32(wallet.Code_SUCCESS) {
		return 0, fmt.Errorf("balance query failed: %v", err)
	}
	return b.Yuan, nil
}

func (c *call) login(ctx context.Context) any {
	sess, ok := c.sc.BNG.Session(ctx, c.env.Token)
	if !ok {
		return c.json(ctx, http.StatusOK, loginRsp{UID: c.env.UID, Error: &bngErr{Code: "INVALID_TOKEN"}})
	}
	bal, err := c.balance(ctx, sess.PlayerID)
	if err != nil {
		logx.WithContext(ctx).Errorf("[cb|bng|u=%s] login balance failed uid=%s: %v", sess.PlayerID, c.env.UID, err)
		return status(http.StatusServiceUnavailable)
	}
	brand, mode := sess.Brand, sess.Mode
	if brand == "" {
		brand = "*"
	}
	if mode == "" {
		mode = "REAL"
	}
	return c.json(ctx, http.StatusOK, loginRsp{
		UID: c.env.UID, Player: &rspPlayer{ID: sess.PlayerID, Brand: brand, Currency: sess.Currency, Mode: mode},
		Balance: &bngBalance{Value: bal2(bal), Version: c.sc.BNG.ReadVersion(ctx, sess.PlayerID, sess.Currency)},
	})
}

func (c *call) getBalance(ctx context.Context) any {
	var args balanceArgs
	_ = json.Unmarshal(c.env.Args, &args)
	bal, err := c.balance(ctx, args.Player.ID)
	if err != nil {
		return status(http.StatusServiceUnavailable)
	}
	return c.json(ctx, http.StatusOK, balanceRsp{UID: c.env.UID, Balance: &bngBalance{Value: bal2(bal), Version: c.sc.BNG.ReadVersion(ctx, args.Player.ID, args.Player.Currency)}})
}

// locked runs fn under the player's wallet lock.
func (c *call) locked(ctx context.Context, account string, fn func(ctx context.Context) any) any {
	var out any
	if err := c.f.WithUser(ctx, walletflow.ParseUsername(account), func(ctx context.Context) error { out = fn(ctx); return nil }); err != nil {
		logx.WithContext(ctx).Errorf("[cb|bng|u=%s] lock failed: %v", account, err)
		return status(http.StatusServiceUnavailable)
	}
	return out
}

// resettle sets a settled round's payout to newWin: the payout so far is taken back, then the new one paid.
func (c *call) resettle(ctx context.Context, ln, rid, gameID string, prevWin, newWin float64) error {
	if prevWin > 0 {
		if _, err := c.f.Rollback(ctx, walletflow.RollbackIn{VenCode: vbng.Code, Username: ln, GameKey: gameID, OrderKey: rid, Category: 8, Amount: prevWin}); err != nil && !invalidStatus(err) {
			return err
		}
	}
	_, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vbng.Code, Username: ln, GameKey: gameID, OrderKey: rid, Payout: newWin})
	return err
}

func (c *call) transaction(ctx context.Context) any {
	var args txnArgs
	if err := json.Unmarshal(c.env.Args, &args); err != nil {
		return status(http.StatusInternalServerError)
	}
	env, ln, ccy := &c.env, args.Player.ID, args.Player.Currency
	rid := roundKey(env, args.RoundID.String())
	bet, _ := parseDec(args.Bet)
	win, hasWin := parseDec(args.Win)
	isBonus := len(args.Bonus) > 0 && string(args.Bonus) != "null"
	if isBonus {
		bet = 0 // a bonus never charges the stake
	}
	return c.locked(ctx, ln, func(ctx context.Context) any {
		st := c.sc.BNG
		round := st.Round(ctx, ln, rid)
		version := func() *bngBalance {
			b, _ := c.balance(ctx, ln)
			return &bngBalance{Value: bal2(b), Version: st.ReadVersion(ctx, ln, ccy)}
		}
		balErr := func(code string) any {
			return c.json(ctx, http.StatusOK, balanceRsp{UID: env.UID, Error: &bngErr{Code: code}, Balance: version()})
		}
		if _, done := round.Txns[env.UID]; done {
			return c.json(ctx, http.StatusOK, balanceRsp{UID: env.UID, Balance: version()})
		}
		game := env.GameID
		switch {
		case bet > 0 && !round.Anchor:
			if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vbng.Code, Username: ln, GameKey: game, OrderKey: rid, RoundNo: rid, Currency: ccy, Amount: bet, At: parseCAt(env.CAt)}); err != nil {
				logx.WithContext(ctx).Errorf("[cb|bng|u=%s|k=%s] bet failed uid=%s: %v", ln, rid, env.UID, err)
				return balErr("FUNDS_EXCEED")
			}
			round.Anchor = true
			round.Bet += bet
			c.enqueue(ctx, ln, rid)
		case bet > 0 && round.Anchor:
			if _, err := c.f.Append(ctx, walletflow.AppendIn{VenCode: vbng.Code, Username: ln, GameKey: game, OrderKey: rid, RoundNo: rid, Extra: bet}); err != nil {
				logx.WithContext(ctx).Errorf("[cb|bng|u=%s|k=%s] append bet failed uid=%s: %v", ln, rid, env.UID, err)
				return balErr("FUNDS_EXCEED")
			}
			round.Bet += bet
		case !round.Anchor && (hasWin || isBonus):
			if _, err := c.f.Bet(ctx, walletflow.BetIn{VenCode: vbng.Code, Username: ln, GameKey: game, OrderKey: rid, RoundNo: rid, Currency: ccy, At: parseCAt(env.CAt)}); err != nil {
				logx.WithContext(ctx).Errorf("[cb|bng|u=%s|k=%s] zero-stake bet failed uid=%s: %v", ln, rid, env.UID, err)
				return status(http.StatusServiceUnavailable)
			}
			round.Anchor = true
		}
		if hasWin {
			round.Win += win
			if !round.Settled {
				if _, err := c.f.Settle(ctx, walletflow.SettleIn{VenCode: vbng.Code, Username: ln, GameKey: game, OrderKey: rid, Payout: round.Win}); err != nil {
					logx.WithContext(ctx).Errorf("[cb|bng|u=%s|k=%s] settle failed uid=%s: %v", ln, rid, env.UID, err)
					return status(http.StatusServiceUnavailable)
				}
				round.Settled = true
				c.dequeue(ctx, ln, rid)
			} else if err := c.resettle(ctx, ln, rid, game, round.Win-win, round.Win); err != nil {
				logx.WithContext(ctx).Errorf("[cb|bng|u=%s|k=%s] resettle failed uid=%s: %v", ln, rid, env.UID, err)
				return status(http.StatusServiceUnavailable)
			}
			if err := c.f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: vbng.Code, Username: ln, GameKey: game, OrderKey: rid, Valid: round.Bet, BetCap: round.Bet}); err != nil {
				logx.WithContext(ctx).Infof("[cb|bng|u=%s|k=%s] confirm valid failed (ignored): %v", ln, rid, err)
			}
		}
		round.Txns[env.UID] = [2]float64{bet, win}
		st.SaveRound(ctx, ln, rid, round)
		b, err := c.balance(ctx, ln)
		if err != nil {
			return status(http.StatusServiceUnavailable)
		}
		return c.json(ctx, http.StatusOK, balanceRsp{UID: env.UID, Balance: &bngBalance{Value: bal2(b), Version: st.BumpVersion(ctx, ln, ccy)}})
	})
}

func (c *call) rollback(ctx context.Context) any {
	var args rollbackArgs
	if err := json.Unmarshal(c.env.Args, &args); err != nil {
		return status(http.StatusInternalServerError)
	}
	env, ln, ccy := &c.env, args.Player.ID, args.Player.Currency
	rid := roundKey(env, args.RoundID.String())
	return c.locked(ctx, ln, func(ctx context.Context) any {
		st := c.sc.BNG
		round := st.Round(ctx, ln, rid)
		applied, known := round.Txns[args.TransactionUID]
		moved := false
		if known {
			switch {
			case !round.Settled && len(round.Txns) == 1:
				if _, err := c.f.Cancel(ctx, walletflow.CancelIn{VenCode: vbng.Code, Username: ln, GameKey: env.GameID, OrderKey: rid, Refund: round.Bet}); err != nil {
					logx.WithContext(ctx).Errorf("[cb|bng|u=%s|k=%s] rollback cancel failed uid=%s: %v", ln, rid, env.UID, err)
					return status(http.StatusServiceUnavailable)
				}
				round = &vbng.Round{Txns: map[string][2]float64{}}
				moved = true
			case round.Settled:
				prevWin := round.Win // the payout booked so far
				round.Bet -= applied[0]
				round.Win -= applied[1]
				if err := c.resettle(ctx, ln, rid, env.GameID, prevWin, round.Win); err != nil {
					logx.WithContext(ctx).Errorf("[cb|bng|u=%s|k=%s] rollback resettle failed uid=%s: %v", ln, rid, env.UID, err)
					return status(http.StatusServiceUnavailable)
				}
				delete(round.Txns, args.TransactionUID)
				moved = true
			default:
				logx.WithContext(ctx).Infof("[cb|bng|u=%s|k=%s] rollback of an appended bet in an open round: nothing to do uid=%s", ln, rid, env.UID)
				delete(round.Txns, args.TransactionUID)
			}
			st.SaveRound(ctx, ln, rid, round)
		}
		b, err := c.balance(ctx, ln)
		if err != nil {
			return status(http.StatusServiceUnavailable)
		}
		var ver int64
		if moved {
			ver = st.BumpVersion(ctx, ln, ccy)
		} else {
			ver = st.ReadVersion(ctx, ln, ccy)
		}
		return c.json(ctx, http.StatusOK, balanceRsp{UID: env.UID, Balance: &bngBalance{Value: bal2(b), Version: ver}})
	})
}

// invalidStatus is the wallet saying the order is not in a state this can be done to (already settled, for instance).
func invalidStatus(err error) bool {
	var be *wallet.BizError
	return errors.As(err, &be) && be.Code == wallet.Code_INVALID_ORDER_STATUS
}

// enqueue queues a round that has a bet and no settle yet, for the sweeper. A failure is logged, never answered.
func (c *call) enqueue(ctx context.Context, player, round string) {
	if c.sc.BNGRounds == nil {
		return
	}
	if err := c.sc.BNGRounds.Enqueue(ctx, player, round); err != nil {
		logx.WithContext(ctx).Errorf("[cb|bng|u=%s|k=%s] queueing the round for settlement failed: %v", player, round, err)
	}
}

// dequeue takes a round out of the sweeper's queue: the callback settled it.
func (c *call) dequeue(ctx context.Context, player, round string) {
	if c.sc.BNGRounds == nil {
		return
	}
	_ = c.sc.BNGRounds.Dequeue(ctx, player, round)
}
