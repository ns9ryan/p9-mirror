// Package ka is the KA Gaming vendor: game launch, the one-time launch tokens its start callback checks, and the hash of its
// callbacks. The callbacks are in internal/logic/ka.
package ka

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
)

const Code = "KA"

// Config is t_vendor_config.settings for KA Gaming (same keys as the legacy gateway).
type Config struct {
	PartnerName   string `json:"partner_name"`    // partner identifier (p=)
	AccessKey     string `json:"access_key"`      // access key from KA (ak=)
	SecretKey     string `json:"secret_key"`      // HMAC-SHA256 key of the wallet callbacks
	GameLaunchURL string `json:"game_launch_url"` // KAGASERVER launch link prefix
}

func (c *Config) Validate() error { return nil }

// HashOK checks the callback's hash query parameter against HMAC-SHA256(secret, raw body). An empty secret never matches.
func HashOK(got string, body []byte, secret string) bool {
	if secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(got))
}

// ---- launch tokens --------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

// tokenTTL bounds how long a launch link is valid before start must use it.
const tokenTTL = 15 * time.Minute

// Session is what a launch token stands for. KA's launch link carries no signature, so the token is what proves the
// player/game pair was issued by us.
type Session struct {
	PlayerID string `json:"player_id"`
	GameID   string `json:"game_id"`
	Currency string `json:"currency"`
}

// Tokens stores launch tokens under the legacy key, so a token issued by either gateway is honoured by both. A token is not
// consumed: KA's client sends start again on an iframe reload with the same token, so it works until it expires.
type Tokens struct{ kv KV }

func NewTokens(kv KV) *Tokens { return &Tokens{kv: kv} }

func tokenKey(token string) string { return "ka:launch_token:" + token }

func (t *Tokens) Save(ctx context.Context, token string, s Session) error {
	if token == "" {
		return errors.New("token is required")
	}
	b, _ := json.Marshal(s)
	return t.kv.Set(ctx, tokenKey(token), string(b), tokenTTL)
}

// Find returns nil when the token is unknown or expired.
func (t *Tokens) Find(ctx context.Context, token string) (*Session, error) {
	v, ok, err := t.kv.Get(ctx, tokenKey(token))
	if err != nil || !ok {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal([]byte(v), &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg    *vendorcfg.Store
	cur    Currencies
	tokens *Tokens
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, t *Tokens) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, tokens: t}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch stores a one-time token for the player and builds the launch link; there is no call to KA.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.GameLaunchURL == "" || cfg.PartnerName == "" || cfg.AccessKey == "" {
		return nil, errors.New("ka: game_launch_url / partner_name / access_key not configured")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("ka: game_ven_key (KA game id) is required")
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("ka: %w", err)
		}
	}
	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(nb)
	if err := l.tokens.Save(ctx, token, Session{PlayerID: p.Username, GameID: p.GameVenKey, Currency: ccy}); err != nil {
		return nil, fmt.Errorf("ka: cache launch token failed: %w", err)
	}
	q := url.Values{}
	q.Set("g", p.GameVenKey)
	q.Set("p", cfg.PartnerName)
	q.Set("u", p.Username)
	q.Set("t", token)
	q.Set("ak", cfg.AccessKey)
	q.Set("cr", ccy)
	q.Set("loc", lang)
	if p.BackUrl != "" {
		q.Set("l", p.BackUrl)
	}
	return Rsp{Username: p.Username, GameUrl: strings.TrimRight(cfg.GameLaunchURL, "/") + "/?" + q.Encode()}, nil
}
