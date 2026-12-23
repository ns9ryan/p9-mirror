// Package heibao is the Heibao vendor: game launch and request signing. Its settlement callback is in
// internal/logic/heibao.
//
// Both directions are JSON signed the same way: md5 over the sorted "name=value" pairs joined by "&" with
// "&key=<secret>" appended, as lower-case hex.
package heibao

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// Code is the vendor code of t_vendor_config.
const Code = "HEIBAO"

// WalletCode is the vendor code the wallet and the game catalog know Heibao's orders under.
const WalletCode = "BP_"

// Config is t_vendor_config.settings for Heibao (same keys as the legacy gateway).
type Config struct {
	OperatorID    string `json:"operator_id"`
	AppID         string `json:"app_id"`
	Secret        string `json:"secret"`
	DefaultDomain string `json:"default_domain"`
	RegionDomain  string `json:"region_domain"`
	Region        string `json:"region"`
	Currency      string `json:"currency"`
}

func (c *Config) Validate() error {
	if c.Secret == "" {
		return errors.New("secret is required")
	}
	return nil
}

// BuildSign signs params (all values already text, "sign" not among them).
func BuildSign(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + params[k]
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + "&key=" + secret))
	return hex.EncodeToString(sum[:])
}

// VerifySign compares a callback's signature with the one its fields give, in constant time.
func VerifySign(params map[string]string, secret, got string) bool {
	return secret != "" && subtle.ConstantTimeCompare([]byte(BuildSign(params, secret)), []byte(got)) == 1
}

// ---- launch ---------------------------------------------------------------------------------------

// Balancer is the player's wallet balance (the launch tells Heibao how much the player brings).
type Balancer interface {
	Balance(ctx context.Context, username string) (*walletflow.Balance, error)
}

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg  *vendorcfg.Store
	bal  Balancer
	cur  Currencies
	http call.HTTPDoer
	now  func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, b Balancer, cur Currencies, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, bal: b, cur: cur, http: h, now: time.Now}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
	Token    string `json:"token,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return r.Token }

type playerInfo struct {
	UserName  string `json:"userName"`
	Currency  string `json:"currency"`
	Coin      int64  `json:"coin"`
	Lang      string `json:"lang"`
	GameField int    `json:"gameField"`
	HideTime  int    `json:"hideTime"`
	HideGName int    `json:"hideGName"`
	Region    string `json:"region"`
	TranType  int    `json:"tranType"`
	CuSession string `json:"cuSession"`
}

type enterReq struct {
	OperatorID string `json:"operatorID"`
	RD         string `json:"rd"`
	T          string `json:"t"`
	Sign       string `json:"sign"`
	Region     string `json:"region"`
	GameKey    string `json:"gameKey"`
	PlayerInfo string `json:"playerInfo"`
}

// Launch asks Heibao for the game's entry url. game_ven_key is the game key.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.RegionDomain == "" {
		return nil, errors.New("heibao: region_domain not configured")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("heibao: game_ven_key is required")
	}
	bal, err := l.bal.Balance(ctx, p.UserId)
	if err != nil {
		return nil, fmt.Errorf("heibao: get balance failed: %w", err)
	}
	ccy := currency.Normalize(p.Currency)
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && ccy != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("heibao: %w", err)
		}
	}
	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	id, _ := strconv.ParseInt(p.UserId, 10, 64)
	pi, _ := json.Marshal(playerInfo{UserName: "user" + strconv.FormatInt(id, 10), Currency: ccy, Coin: money.FloorMinor(bal.Yuan, 4), Lang: lang, Region: cfg.Region})

	operatorID := cfg.OperatorID + cfg.AppID
	rd, t := strconv.Itoa(rand.Intn(100000)), strconv.FormatInt(l.now().UnixMilli(), 10)
	sign := BuildSign(map[string]string{"operatorID": operatorID, "rd": rd, "t": t, "region": cfg.Region, "gameKey": p.GameVenKey, "playerInfo": string(pi)}, cfg.Secret)
	body, _ := json.Marshal(enterReq{OperatorID: operatorID, RD: rd, T: t, Sign: sign, Region: cfg.Region, GameKey: p.GameVenKey, PlayerInfo: string(pi)})
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.RegionDomain, "/")+"/op/enterGameUrl", body, nil)
	if err != nil {
		return nil, fmt.Errorf("heibao: enterGameUrl: %w", err)
	}
	var r struct {
		Code int    `json:"code"`
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("heibao: parse response: %w body=%s", err, raw)
	}
	if r.Code != 0 {
		return nil, fmt.Errorf("heibao: vendor error code=%d", r.Code)
	}
	var d struct {
		EnterURL string `json:"enterUrl"`
	}
	if err := json.Unmarshal([]byte(r.Data), &d); err != nil || d.EnterURL == "" {
		return nil, errors.New("heibao: empty enterUrl returned")
	}
	logx.WithContext(ctx).Infof("[login|heibao|u=%s] login ok", p.UserId)
	return Rsp{Username: p.UserId, GameUrl: d.EnterURL}, nil
}
