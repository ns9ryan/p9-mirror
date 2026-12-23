// Package luckoai is the LuckoAI vendor: game launch and request signing. Its wallet callbacks are in
// internal/logic/luckoai.
//
// Both directions are JSON and signed the same way: md5(secret_key + "&" + sorted "name=value" pairs joined by
// "&"), where empty values and "sign" itself are left out.
package luckoai

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "LUCKOAI"

// LuckoAI answer codes used here.
const (
	CodeSuccess     = 200
	CodeUserExisted = 700102 // createMember: the player already exists
)

// Config is t_vendor_config.settings for LuckoAI (same keys as the legacy gateway).
type Config struct {
	MerchantCode string `json:"merchant_code"` // the agent_id of every call
	SecretKey    string `json:"secret_key"`
	BaseAPIURL   string `json:"base_api_url"`
}

func (c *Config) Validate() error {
	if c.MerchantCode == "" || c.SecretKey == "" {
		return errors.New("merchant_code and secret_key are required")
	}
	return nil
}

// BuildSign is LuckoAI's signature over params (name to the value as text).
func BuildSign(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if v != "" && !strings.EqualFold(k, "sign") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	pairs := make([]string, len(keys))
	for i, k := range keys {
		pairs[i] = k + "=" + params[k]
	}
	sum := md5.Sum([]byte(secret + "&" + strings.Join(pairs, "&")))
	return hex.EncodeToString(sum[:])
}

// VerifySign compares a received signature (hex, any case) in constant time. An empty secret never matches.
func VerifySign(params map[string]string, secret, got string) bool {
	if secret == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(BuildSign(params, secret)), []byte(strings.ToLower(got))) == 1
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
	Device(ctx context.Context, venCode, device, fallback string) string
	ValidateGame(ctx context.Context, venKey string) error
}

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	cur     Currencies
	http    call.HTTPDoer
	now     func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, http: h, now: time.Now}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
	Token    string `json:"token,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return r.Token }

type reply struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Url   string `json:"url"`
		Token string `json:"token"`
	} `json:"data"`
}

// post signs params and posts them as JSON to LuckoAI's member API.
func (l *Launcher) post(ctx context.Context, cfg Config, path string, params map[string]string, ints map[string]int64) (reply, error) {
	signed := make(map[string]string, len(params)+len(ints))
	for k, v := range params {
		signed[k] = v
	}
	for k, v := range ints {
		signed[k] = strconv.FormatInt(v, 10)
	}
	body := map[string]any{}
	for k, v := range params {
		if v != "" {
			body[k] = v
		}
	}
	for k, v := range ints {
		body[k] = v
	}
	body["sign"] = BuildSign(signed, cfg.SecretKey)
	b, _ := json.Marshal(body)
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.BaseAPIURL, "/")+path, b, nil)
	if err != nil {
		return reply{}, fmt.Errorf("luckoai: %s: %w", path, err)
	}
	var r reply
	if err := json.Unmarshal(raw, &r); err != nil {
		return reply{}, fmt.Errorf("luckoai: parse %s: %w body=%s", path, err, raw)
	}
	return r, nil
}

// Launch makes sure the player exists on LuckoAI and logs them in. The player is named by the account name.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	if p.GameVenKey != "" {
		if err := l.catalog.ValidateGame(ctx, p.GameVenKey); err != nil {
			return nil, err
		}
	}
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" {
		return nil, errors.New("luckoai: base_api_url not configured")
	}
	account := p.Username
	if account == "" {
		account = "user" + p.UserId
	}
	ccy := currency.Normalize("USDT")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("luckoai: %w", err)
		}
	}
	device := l.catalog.Device(ctx, Code, strconv.Itoa(p.DeviceType), "h5")
	lang := l.catalog.Lang(ctx, Code, p.Language, "en-US")

	r, err := l.post(ctx, cfg, "/api/member/create",
		map[string]string{"agent_id": cfg.MerchantCode, "user_id": account, "user_name": account},
		map[string]int64{"timestamp": l.now().UnixMilli()})
	if err != nil {
		return nil, err
	}
	if r.Code != CodeSuccess && r.Code != CodeUserExisted {
		return nil, fmt.Errorf("luckoai: create member code=%d msg=%s", r.Code, r.Message)
	}

	// LuckoAI wants a token of 8 to 32 characters that we make up; nothing refers to it afterwards.
	tb := make([]byte, 8)
	if _, err := rand.Read(tb); err != nil {
		return nil, err
	}
	r, err = l.post(ctx, cfg, "/api/member/login", map[string]string{
		"agent_id": cfg.MerchantCode, "user_id": account, "token": "token" + hex.EncodeToString(tb), "platform": device,
		"language": lang, "currency": ccy, "game_code": p.GameVenKey, "callback": p.BackUrl,
	}, map[string]int64{"timestamp": l.now().UnixMilli()})
	if err != nil {
		return nil, err
	}
	if r.Code != CodeSuccess {
		return nil, fmt.Errorf("luckoai: login code=%d msg=%s", r.Code, r.Message)
	}
	if r.Data.Url == "" {
		return nil, errors.New("luckoai: empty game url")
	}
	logx.WithContext(ctx).Infof("[login|luckoai|u=%s] login ok", account)
	return Rsp{Username: account, GameUrl: r.Data.Url, Token: r.Data.Token}, nil
}
