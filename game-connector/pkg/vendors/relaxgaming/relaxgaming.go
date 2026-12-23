// Package relaxgaming is the Relax Gaming (RT775RELAXGAMING) vendor, reached through the DCS (Dot Connections) single-wallet
// aggregator: game launch, the launch tokens DCS echoes on its callbacks, the callback signature, the queue of bets still
// waiting for their result and the sweeper that settles them from DCS getBetData. The callbacks are in internal/logic/relaxgaming.
package relaxgaming

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// Code is the vendor code of t_vendor_config and of the wallet.
const Code = "RT775RELAXGAMING"

const (
	loginGamePath = "/dcs/loginGame"
	tokenTTL      = 12 * time.Hour
	// maxUIDLen / maxReturnURLLen are the DCS column limits: brand_uid String(25), return_url String(50).
	maxUIDLen       = 25
	maxReturnURLLen = 50
	codeSuccess     = 1000
)

// Config is t_vendor_config.settings for Relax Gaming: api_key, api_url, brand_id and get_bet_data_url (country_code is
// optional). ApiKey signs both directions,
// BrandID is the merchant brand id DCS issued, ApiURL is the DCS {api_url}, CountryCode the ISO 3166-1 alpha-2 code sent on
// loginGame (DCS requires one).
type Config struct {
	BrandID     string `json:"brand_id"`
	ApiKey      string `json:"api_key"`
	ApiURL      string `json:"api_url"`
	BetDataURL  string `json:"get_bet_data_url"` // DCS getBetData host; falls back to api_url
	CountryCode string `json:"country_code"`
}

func (c *Config) Validate() error { return nil }

// DCS answers of a callback that fails authentication.
const (
	CodeSignErr      = 5000
	CodeBrandMissing = 5005
)

// signOf is DCS's request signature: UPPER(MD5(parts + api_key)), where parts are the fields of the call joined without a separator.
func signOf(parts, apiKey string) string {
	sum := md5.Sum([]byte(parts + apiKey))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// Verify checks a callback: its brand_id must be the configured one and its sign must match parts. It returns the DCS code to
// answer with, or 0 when the call is genuine.
func (c Config) Verify(brandID, sign, parts string) int {
	if c.BrandID == "" || c.ApiKey == "" || brandID != c.BrandID {
		return CodeBrandMissing
	}
	if subtle.ConstantTimeCompare([]byte(signOf(parts, c.ApiKey)), []byte(strings.ToUpper(sign))) != 1 {
		return CodeSignErr
	}
	return 0
}

// Sign is signOf for the callers outside the package that need to build a signed call (tests).
func Sign(parts, apiKey string) string { return signOf(parts, apiKey) }

// ---- launch tokens --------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

// Session is what a launch token stands for. DCS echoes the token on login/getBalance/wager, and those callbacks must refuse
// an unknown one.
type Session struct {
	PlayerID string `json:"player_id"`
	Currency string `json:"currency"`
}

// Tokens stores launch tokens under the legacy key, so a token issued by either gateway is honoured by both.
type Tokens struct{ kv KV }

func NewTokens(kv KV) *Tokens { return &Tokens{kv: kv} }

func tokenKey(token string) string { return "relaxgaming:token:" + token }

func (t *Tokens) Save(ctx context.Context, token string, s Session) error {
	if token == "" {
		return errors.New("token is required")
	}
	b, _ := json.Marshal(s)
	return t.kv.Set(ctx, tokenKey(token), string(b), tokenTTL)
}

// Find returns nil when the token is unknown or expired. Like the legacy gateway, every successful lookup slides the TTL, so a
// token lives for tokenTTL after its last callback.
func (t *Tokens) Find(ctx context.Context, token string) (*Session, error) {
	v, ok, err := t.kv.Get(ctx, tokenKey(token))
	if err != nil || !ok {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal([]byte(v), &s); err != nil {
		return nil, err
	}
	if err := t.kv.Set(ctx, tokenKey(token), v, tokenTTL); err != nil {
		logx.WithContext(ctx).Errorf("[cb|relaxgaming] sliding the token ttl failed: %v", err)
	}
	return &s, nil
}

// ---- launch ---------------------------------------------------------------------------------------

// dcsLanguages is the DCS appendix 4.3 language list (zh_hans/zh_hant/pt-BR are handled in mapLanguage).
var dcsLanguages = map[string]bool{
	"ko": true, "kr": true, "en": true, "th": true, "vi": true, "id": true, "ja": true,
	"bg": true, "cz": true, "de": true, "el": true, "tr": true, "es": true, "fi": true,
	"fr": true, "hu": true, "it": true, "nl": true, "no": true, "pl": true, "pt": true,
	"ro": true, "ru": true, "sk": true, "sv": true, "da": true, "ka": true, "lv": true,
	"uk": true, "et": true,
}

// mapLanguage converts a gateway language tag (e.g. "en-US", "zh-CN") to a DCS code. Anything unsupported falls back to "en".
func mapLanguage(lang string) string {
	l := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(lang), "_", "-"))
	switch l {
	case "":
		return "en"
	case "zh", "zh-cn", "zh-sg", "zh-hans":
		return "zh_hans"
	case "zh-tw", "zh-hk", "zh-mo", "zh-hant":
		return "zh_hant"
	case "pt-br":
		return "pt-BR"
	case "cs":
		return "cz"
	case "nb", "nn":
		return "no"
	}
	if i := strings.Index(l, "-"); i > 0 {
		l = l[:i]
	}
	if dcsLanguages[l] {
		return l
	}
	return "en"
}

// signLogin implements DCS 2.1: UPPER(MD5(brand_id+brand_uid+api_key)).
func signLogin(brandID, brandUID, apiKey string) string {
	sum := md5.Sum([]byte(brandID + brandUID + apiKey))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg    *vendorcfg.Store
	cur    Currencies
	tokens *Tokens
	http   call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, t *Tokens, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, tokens: t, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type loginGameReq struct {
	BrandID     string `json:"brand_id"`
	Sign        string `json:"sign"`
	BrandUID    string `json:"brand_uid"`
	Token       string `json:"token"`
	GameID      int    `json:"game_id"`
	Currency    string `json:"currency"`
	Language    string `json:"language"`
	Channel     string `json:"channel"`
	CountryCode string `json:"country_code"`
	ReturnURL   string `json:"return_url,omitempty"`
}

type loginGameResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		GameURL string `json:"game_url"`
	} `json:"data"`
}

// Launch stores a launch token for the player and asks DCS /dcs/loginGame for the game url. game_ven_key must be the DCS game_id.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.ApiURL == "" || cfg.BrandID == "" || cfg.ApiKey == "" {
		return nil, errors.New("relaxgaming: api_url / brand_id / api_key not configured")
	}
	if p.UserId == "" {
		return nil, errors.New("relaxgaming: user_id not set")
	}
	if len(p.UserId) > maxUIDLen {
		return nil, fmt.Errorf("relaxgaming: user_id %q exceeds %d chars", p.UserId, maxUIDLen)
	}
	gameID, err := strconv.Atoi(p.GameVenKey)
	if err != nil {
		return nil, fmt.Errorf("relaxgaming: game_ven_key %q is not a DCS game_id", p.GameVenKey)
	}

	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("relaxgaming: %w", err)
		}
	}

	var channel string // legacy: only pc and mobile are named, any other device type sends none
	switch p.DeviceType {
	case 1:
		channel = "pc"
	case 2:
		channel = "mobile"
	}
	country := cfg.CountryCode
	if country == "" {
		country = "CN"
	}
	lg := logx.WithContext(ctx)
	returnURL := p.BackUrl
	if len(returnURL) > maxReturnURLLen {
		lg.Infof("[login|relaxgaming|u=%s] back_url longer than %d chars, omitted", p.UserId, maxReturnURLLen)
		returnURL = ""
	}

	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(nb)
	if err := l.tokens.Save(ctx, token, Session{PlayerID: p.UserId, Currency: ccy}); err != nil {
		return nil, fmt.Errorf("relaxgaming: save token failed: %w", err)
	}

	body, err := json.Marshal(loginGameReq{
		BrandID:     cfg.BrandID,
		Sign:        signLogin(cfg.BrandID, p.UserId, cfg.ApiKey),
		BrandUID:    p.UserId,
		Token:       token,
		GameID:      gameID,
		Currency:    ccy,
		Language:    mapLanguage(p.Language),
		Channel:     channel,
		CountryCode: country,
		ReturnURL:   returnURL,
	})
	if err != nil {
		return nil, fmt.Errorf("relaxgaming: marshal request failed: %w", err)
	}
	apiURL := strings.TrimRight(cfg.ApiURL, "/") + loginGamePath
	lg.Infof("[login|relaxgaming|u=%s] loginGame outbound request: POST %s game_id=%d currency=%s", p.UserId, apiURL, gameID, ccy)
	_, raw, err := call.PostJSON(ctx, l.http, apiURL, body, nil)
	if err != nil {
		return nil, fmt.Errorf("relaxgaming: loginGame request failed: %w", err)
	}
	var resp loginGameResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		lg.Errorf("[login|relaxgaming|u=%s] unmarshal loginGame response failed: %v, body: %s", p.UserId, err, raw)
		return nil, fmt.Errorf("relaxgaming: parse response failed: %w", err)
	}
	if resp.Code != codeSuccess {
		return nil, fmt.Errorf("relaxgaming: vendor error code=%d msg=%s", resp.Code, resp.Msg)
	}
	if resp.Data.GameURL == "" {
		return nil, errors.New("relaxgaming: empty game_url in response")
	}
	return Rsp{Username: p.UserId, GameUrl: resp.Data.GameURL}, nil
}
