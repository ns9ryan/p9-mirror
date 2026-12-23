// Package atg is the ATG vendor: game launch and request signing. Wallet callbacks are in internal/logic/atg.
package atg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "ATG"

const (
	defaultLocale    = "zh-tw"
	defaultProvider  = 4
	operatorTokenTTL = 9 * time.Minute // ATG's access token lives 10 minutes
	// tokenKey is the legacy Redis key, so old and new gateway share one token.
	tokenKey = "wallet:atg:operator_token"
)

// Config is t_vendor_config.settings for ATG. Operator is the AES iv and API key the AES key of the
// wallet callbacks, as well as the X-Operator / X-Key of the API.
type Config struct {
	APIBaseURL    string `json:"api_base_url"`
	Operator      string `json:"operator"`
	APIKey        string `json:"api_key"`
	ProviderID    int    `json:"provider_id"`
	DefaultLocale string `json:"default_locale"`
}

func (c *Config) Validate() error {
	if c.Operator == "" || c.APIKey == "" {
		return errors.New("operator and api_key are required")
	}
	return nil
}

// Launcher's sockets, defined where they are used.
type (
	Catalog interface {
		Lang(ctx context.Context, venCode, lang, fallback string) string
	}
	Currencies interface {
		VendorCurrencies(ctx context.Context, venCode string) []string
	}
	// KV is the slice of Redis the access-token cache needs.
	KV interface {
		Get(ctx context.Context, key string) (val string, found bool, err error)
		Set(ctx context.Context, key, val string, ttl time.Duration) error
		Del(ctx context.Context, key string) error
	}
)

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	cur     Currencies
	kv      KV
	http    call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, kv KV, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, kv: kv, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type envelope struct {
	Status  string          `json:"status"`
	Data    json.RawMessage `json:"data"`
	Message string          `json:"message"`
}

// Launch registers the player (idempotent on ATG's side), asks for a game key, then for the play URL.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.APIBaseURL == "" {
		return nil, errors.New("atg: api_base_url not configured")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("atg: game_ven_key (gameCode) is required")
	}
	provider := cfg.ProviderID
	if provider <= 0 {
		provider = defaultProvider
	}
	account := p.Username
	if account == "" {
		account = "user" + p.UserId
	}
	// The player's currency must be one the vendor accepts.
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if _, err := currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("atg: %w", err)
		}
	}
	fallback := cfg.DefaultLocale
	if fallback == "" {
		fallback = defaultLocale
	}
	locale := MapLocale(l.catalog.Lang(ctx, Code, p.Language, fallback))
	if locale == "" {
		locale = fallback
	}
	device := "desktop"
	if p.DeviceType == 2 || p.DeviceType == 3 {
		device = "mobile"
	}

	base := strings.TrimRight(cfg.APIBaseURL, "/")
	token, err := l.operatorToken(ctx, base, cfg)
	if err != nil {
		return nil, err
	}
	if err := l.register(ctx, base, token, account, locale); err != nil {
		return nil, err
	}
	key, err := l.gameKey(ctx, base, token, provider, p.GameVenKey, account)
	if err != nil {
		return nil, err
	}
	gameURL, err := l.playURL(ctx, base, token, provider, key, device, locale)
	if err != nil {
		return nil, err
	}
	if p.BackUrl != "" {
		sep := "?"
		if strings.Contains(gameURL, "?") {
			sep = "&"
		}
		gameURL += sep + "goback_url=" + url.QueryEscape(p.BackUrl)
	}
	logx.WithContext(ctx).Infof("[login|atg|u=%s] login ok game=%s provider=%d", account, p.GameVenKey, provider)
	return Rsp{Username: account, GameUrl: gameURL}, nil
}

// get calls an API endpoint and returns the "data" of a successful envelope.
func (l *Launcher) get(ctx context.Context, what, u, token string) (json.RawMessage, error) {
	h := map[string]string{"X-Token": token}
	status, body, err := call.Do(ctx, l.http, http.MethodGet, u, nil, h)
	if err != nil {
		return nil, fmt.Errorf("atg: %s: %w", what, err)
	}
	return openEnvelope(what, status, body)
}

func openEnvelope(what string, status int, body []byte) (json.RawMessage, error) {
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("atg: parse %s response (http %d): %w", what, status, err)
	}
	if !strings.EqualFold(env.Status, "success") {
		return nil, fmt.Errorf("atg: %s status=%s http=%d body=%s", what, env.Status, status, body)
	}
	return env.Data, nil
}

func (l *Launcher) operatorToken(ctx context.Context, base string, cfg Config) (string, error) {
	if tok, ok, err := l.kv.Get(ctx, tokenKey); err == nil && ok && tok != "" {
		return tok, nil
	}
	status, body, err := call.Do(ctx, l.http, http.MethodGet, base+"/token", nil, map[string]string{"X-Operator": cfg.Operator, "X-Key": cfg.APIKey})
	if err != nil {
		return "", fmt.Errorf("atg: get token: %w", err)
	}
	data, err := openEnvelope("token", status, body)
	if err != nil {
		return "", err
	}
	var t struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &t); err != nil || t.Token == "" {
		return "", errors.New("atg: empty token in response")
	}
	if err := l.kv.Set(ctx, tokenKey, t.Token, operatorTokenTTL); err != nil {
		logx.WithContext(ctx).Errorf("[login|atg] caching the token failed: %v", err)
	}
	return t.Token, nil
}

// register creates the player. ATG answers 200 or 201 with "{}", and "user exists" when already there.
func (l *Launcher) register(ctx context.Context, base, token, username, locale string) error {
	payload, _ := json.Marshal(map[string]string{"username": username, "fullname": username, "language": locale})
	status, body, err := call.PostJSON(ctx, l.http, base+"/register", payload, map[string]string{"X-Token": token})
	if err != nil {
		return fmt.Errorf("atg: register: %w", err)
	}
	ok2xx := status == 200 || status == 201
	if ok2xx && (len(body) == 0 || string(bytes.TrimSpace(body)) == "{}") {
		return nil
	}
	msg := strings.ToLower(string(body))
	if strings.Contains(msg, "user exists") || strings.Contains(msg, "already") {
		return nil
	}
	if strings.Contains(msg, "token") || strings.Contains(msg, "unauthorized") {
		_ = l.kv.Del(ctx, tokenKey) // the cached token is stale
	}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		if ok2xx {
			return nil
		}
		return fmt.Errorf("atg: register http=%d body=%s", status, body)
	}
	if strings.EqualFold(env.Status, "success") || (env.Status == "" && ok2xx) {
		return nil
	}
	return fmt.Errorf("atg: register failed http=%d status=%s body=%s", status, env.Status, body)
}

func (l *Launcher) gameKey(ctx context.Context, base, token string, provider int, gameCode, username string) (string, error) {
	u := fmt.Sprintf("%s/game-providers/%d/games/%s/key?%s", base, provider, url.PathEscape(gameCode), url.Values{"username": {username}}.Encode())
	data, err := l.get(ctx, "game key", u, token)
	if err != nil {
		return "", err
	}
	var k struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(data, &k); err != nil || k.Key == "" {
		return "", errors.New("atg: empty game key")
	}
	return k.Key, nil
}

func (l *Launcher) playURL(ctx context.Context, base, token string, provider int, key, device, locale string) (string, error) {
	q := url.Values{"key": {key}, "type": {device}, "locale": {locale}}
	data, err := l.get(ctx, "play", fmt.Sprintf("%s/game-providers/%d/play?%s", base, provider, q.Encode()), token)
	if err != nil {
		return "", err
	}
	// "url" is a string, or a list whose first entry is used.
	var m map[string]any
	if err := json.Unmarshal(data, &m); err == nil {
		switch v := m["url"].(type) {
		case string:
			if v != "" {
				return v, nil
			}
		case []any:
			if len(v) > 0 {
				if s, ok := v[0].(string); ok && s != "" {
					return s, nil
				}
			}
		}
	}
	return "", fmt.Errorf("atg: empty play url body=%s", data)
}

// MapLocale reduces a platform language tag to the values ATG allows: zh-cn, zh-tw, en, vn, th.
func MapLocale(lang string) string {
	lang = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(lang)), "_", "-")
	switch {
	case lang == "":
		return ""
	case lang == "zh-tw" || lang == "zh-hk" || lang == "zh-mo" || strings.Contains(lang, "hant") || strings.HasSuffix(lang, "-tw") || strings.HasSuffix(lang, "-hk"):
		return "zh-tw"
	case strings.HasPrefix(lang, "zh"):
		return "zh-cn"
	case lang == "vn" || strings.HasPrefix(lang, "vi"):
		return "vn"
	case strings.HasPrefix(lang, "th"):
		return "th"
	}
	return "en"
}
