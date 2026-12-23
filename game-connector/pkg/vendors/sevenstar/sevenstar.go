// Package sevenstar is the SevenStar vendor: game launch, request signing, and the Redis state its wallet callback
// reads (the open bets, and the bets of each order). Its callback is in internal/logic/sevenstar.
package sevenstar

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/sweep"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

const Code = "SEVENSTAR"

// Currency is the currency of every SevenStar order.
const Currency = "USDT"

// GameKey is what the order list records SevenStar's orders under.
const GameKey = "sevenstar"

// QueueName gives the legacy Redis key wallet:sevenstar:settle:pending (the bets still open).
const QueueName = "sevenstar"

// Config is t_vendor_config.settings for SevenStar (same keys as the legacy gateway).
type Config struct {
	ApiURL       string `json:"api_url"`
	ApiKey       string `json:"api_key"`
	ApiSecret    string `json:"api_secret"`
	MerchantCode string `json:"merchant_code"`
}

func (c *Config) Validate() error {
	if c.ApiSecret == "" {
		return errors.New("api_secret is required")
	}
	return nil
}

// Signature is base64(HMAC-SHA256(secret, "<method>\n<path>\n<timestamp>\n<nonce>\n<body>")).
func Signature(method, path, timestamp, nonce, body, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(fmt.Sprintf("%s\n%s\n%s\n%s\n%s", method, path, timestamp, nonce, body)))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// SignatureOK compares a received signature in constant time. An empty secret never matches.
func SignatureOK(got, method, path, timestamp, nonce, body, secret string) bool {
	return secret != "" && subtle.ConstantTimeCompare([]byte(got), []byte(Signature(method, path, timestamp, nonce, body, secret))) == 1
}

// ---- state ----------------------------------------------------------------------------------------

// State keeps what the callback needs between calls: the bets still open (a CANCEL only cancels those) and the bets of
// each order (a CANCEL names the order, not its bets), under the legacy keys.
type State struct {
	rds  *redis.Redis
	Open *sweep.Queue
}

func NewState(rds *redis.Redis) *State { return &State{rds: rds, Open: sweep.NewQueue(rds, QueueName)} }

func orderKey(player, orderNo string) string {
	return "wallet:sevenstar:order:" + player + ":" + orderNo
}

// AddOrderBet records a bet of an order, with its stake in cents.
func (s *State) AddOrderBet(ctx context.Context, player, orderNo, betNo string, cents int64) error {
	if player == "" || orderNo == "" || betNo == "" {
		return errors.New("player, order_no and bet_no are required")
	}
	k := orderKey(player, orderNo)
	if err := s.rds.HsetCtx(ctx, k, betNo, strconv.FormatInt(cents, 10)); err != nil {
		return err
	}
	return s.rds.ExpireCtx(ctx, k, int((48 * time.Hour).Seconds()))
}

// OrderBets is the bets of an order and their stakes in cents.
func (s *State) OrderBets(ctx context.Context, player, orderNo string) (map[string]int64, error) {
	m, err := s.rds.HgetallCtx(ctx, orderKey(player, orderNo))
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(m))
	for betNo, v := range m {
		out[betNo], _ = strconv.ParseInt(v, 10, 64)
	}
	return out, nil
}

// IsOpen reports whether the bet was taken and not yet settled or cancelled.
func (s *State) IsOpen(ctx context.Context, player, betNo string) bool {
	m, err := s.Open.Queued(ctx, player, []string{betNo})
	return err == nil && m[betNo]
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	ValidateGame(ctx context.Context, venKey string) error
}

type Balancer interface {
	Balance(ctx context.Context, username string) (*walletflow.Balance, error)
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	bal     Balancer
	http    call.HTTPDoer
	now     func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, b Balancer, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, bal: b, http: h, now: time.Now}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
	Token    string `json:"token,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return r.Token }

type loginData struct {
	PlayerID   string `json:"player_id"`
	WalletType int32  `json:"wallet_type"` // 2: the player's balance stays with us
	Balance    int64  `json:"balance"`     // cents
	TableNo    string `json:"table_no,omitempty"`
}

type loginReq struct {
	MerchantCode string `json:"merchant_code"`
	GameCode     string `json:"game_code"`
	Method       string `json:"method"`
	Timestamp    int64  `json:"timestamp"`
	Data         string `json:"data"`
}

// Launch asks SevenStar for a game url. game_ven_key is "<game code>-<table no>"; the table is for video games only.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.ApiURL == "" {
		return nil, errors.New("sevenstar: api_url not configured")
	}
	gameCode, tableNo, _ := strings.Cut(p.GameVenKey, "-")
	if gameCode != "" {
		if err := l.catalog.ValidateGame(ctx, gameCode); err != nil {
			return nil, err
		}
	}
	bal, err := l.bal.Balance(ctx, p.UserId)
	if err != nil {
		return nil, fmt.Errorf("failed to get balance: %w", err)
	}
	data, _ := json.Marshal(loginData{PlayerID: p.UserId, WalletType: 2, Balance: money.FloorMinor(bal.Yuan, 2), TableNo: tableNo})
	ts := l.now().UnixMilli()
	body, _ := json.Marshal(loginReq{MerchantCode: cfg.MerchantCode, GameCode: gameCode, Method: "login", Timestamp: ts, Data: string(data)})
	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return nil, err
	}
	nonce, tss := hex.EncodeToString(nb), strconv.FormatInt(ts, 10)
	const path = "/api/merchant/v1/request"
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.ApiURL, "/")+path, body, map[string]string{
		"X-Api-Key": cfg.ApiKey, "X-Signature": Signature("POST", path, tss, nonce, string(body), cfg.ApiSecret), "X-Timestamp": tss, "X-Nonce": nonce,
	})
	if err != nil {
		return nil, fmt.Errorf("sevenstar: login request failed: %w", err)
	}
	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Result  string `json:"result"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("sevenstar: parse login response: %w body=%s", err, raw)
	}
	if res.Code != 0 {
		return nil, fmt.Errorf("sevenstar: login failed: %s", res.Message)
	}
	var r struct {
		GameURL string `json:"game_url"`
	}
	if err := json.Unmarshal([]byte(res.Result), &r); err != nil || r.GameURL == "" {
		return nil, errors.New("sevenstar: empty game url returned")
	}
	logx.WithContext(ctx).Infof("[login|sevenstar|u=%s] login ok", p.UserId)
	return Rsp{Username: p.Username, GameUrl: r.GameURL}, nil
}
