// Package pp is the Pragmatic Play vendor: game launch, request hashing, the launch-token store and the
// settlement sweeper. Wallet callbacks are in internal/logic/pp.
//
// PP is a single-wallet ("seamless") vendor. It posts form-encoded calls to /pp/<name> (authenticate, balance,
// bet, result, bonusWin, jackpotWin, promoWin, adjustment, endRound, refund, session/expired), each carrying a
// hash: md5 of the sorted "k=v" fields joined by "&" plus the secret key.
package pp

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// Code is the wallet's vendor code for PP.
const Code = "s_9PP"

// ConfigCode is the t_vendor_config row (the same code).
const ConfigCode = Code

// TokenTTL is how long a launch token lives; every callback that carries it renews it.
const TokenTTL = 15 * time.Minute

// Config is t_vendor_config.settings for PP.
type Config struct {
	SecureLogin    string   `json:"secure_login"`    // PP API user name
	SecretKey      string   `json:"secret_key"`      // key of the hash
	ProviderID     string   `json:"provider_id"`     // providerId of the callbacks, usually pragmaticplay
	CasinoAPIURL   string   `json:"casino_api_url"`  // .../IntegrationService/v3/http/CasinoGameAPI
	StyleName      string   `json:"style_name"`      // GameURL stylename (default secure_login)
	LobbyURL       string   `json:"lobby_url"`       //
	CashierURL     string   `json:"cashier_url"`     //
	DefaultCountry string   `json:"default_country"` // ISO 3166-1 alpha-2
	DefaultGameID  string   `json:"default_game_id"` // last resort when bonusWin/jackpotWin name no game
	DataFeedURL    string   `json:"data_feed_url"`   // .../IntegrationService/v3/DataFeeds
	APIPassword    string   `json:"api_password"`    // Data Feed password (not the hash key)
	DataFeedTypes  []string `json:"data_feed_types"` // RNG slots, LC live, VSB virtual sports; RNG when empty
}

func (c *Config) Validate() error {
	if c.SecretKey == "" {
		return errors.New("secret_key is required")
	}
	return nil
}

func LoadConfig(ctx context.Context, s *vendorcfg.Store) (Config, error) {
	return vendorcfg.Load[Config](ctx, s, ConfigCode)
}

// ---- hash -----------------------------------------------------------------------------------------

// BuildHash is PP's signature: the fields except "hash", sorted by name as "k=v" joined by "&", the secret
// appended with no separator, md5 as lower-case hex.
func BuildHash(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k != "hash" && k != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + params[k]
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + secret))
	return hex.EncodeToString(sum[:])
}

// HashOK compares a received hash with the computed one, ignoring case. An empty hash or secret never matches.
func HashOK(params map[string]string, secret, got string) bool {
	return got != "" && secret != "" && strings.EqualFold(BuildHash(params, secret), got)
}

// ---- launch token ---------------------------------------------------------------------------------

// Session is what a launch remembers for the callbacks that carry its token.
type Session struct {
	UserID   string `json:"user_id"`
	Currency string `json:"currency"`
	GameID   string `json:"game_id"`
}

// Sessions keeps launch tokens under the legacy key, so a token issued by either gateway is honoured by both.
type Sessions struct{ rds *redis.Redis }

func NewSessions(rds *redis.Redis) *Sessions { return &Sessions{rds: rds} }

func sessionKey(token string) string { return "wallet:pp:token:" + token }

func (s *Sessions) Save(ctx context.Context, token string, sess Session) error {
	if token == "" {
		return errors.New("pp: empty token")
	}
	b, _ := json.Marshal(sess)
	return s.rds.SetexCtx(ctx, sessionKey(token), string(b), int(TokenTTL.Seconds()))
}

// Find returns nil when the token is unknown or expired.
func (s *Sessions) Find(ctx context.Context, token string) *Session {
	if token == "" {
		return nil
	}
	v, err := s.rds.GetCtx(ctx, sessionKey(token))
	if err != nil || v == "" {
		return nil
	}
	var sess Session
	if json.Unmarshal([]byte(v), &sess) != nil {
		return nil
	}
	return &sess
}

// Touch renews a token's lifetime.
func (s *Sessions) Touch(ctx context.Context, token string) {
	if token != "" {
		_ = s.rds.ExpireCtx(ctx, sessionKey(token), int(TokenTTL.Seconds()))
	}
}

func (s *Sessions) Delete(ctx context.Context, token string) {
	if token != "" {
		_, _ = s.rds.DelCtx(ctx, sessionKey(token))
	}
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
}

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg      *vendorcfg.Store
	catalog  Catalog
	cur      Currencies
	sessions *Sessions
	http     call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, s *Sessions, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, sessions: s, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
	Token    string `json:"token,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return r.Token }

// iso639 reduces a language tag to the two-letter code PP requires: "zh-TW" and "pt_BR" are refused, so the
// region goes and anything that is still not two letters becomes English.
func iso639(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	if len(lang) != 2 {
		return "en"
	}
	for _, r := range lang {
		if r < 'a' || r > 'z' {
			return "en"
		}
	}
	return lang
}

// Launch stores a launch token and asks PP for the game URL.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	cfg, err := LoadConfig(ctx, l.cfg)
	if err != nil {
		return nil, err
	}
	if cfg.CasinoAPIURL == "" {
		return nil, errors.New("pp: casino_api_url not configured")
	}
	if cfg.SecureLogin == "" || cfg.SecretKey == "" {
		return nil, errors.New("pp: secure_login / secret_key not configured")
	}
	p := req.Param
	if p.GameVenKey == "" {
		return nil, errors.New("pp: game_ven_key (symbol) is required")
	}
	account := p.Username
	if account == "" {
		account = "user" + p.UserId
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("pp: %w", err)
		}
	}
	country := first(cfg.DefaultCountry, "US")
	platform := "WEB"
	if p.DeviceType == 2 || p.DeviceType == 3 {
		platform = "MOBILE"
	}
	tb := make([]byte, 16)
	if _, err := rand.Read(tb); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tb)
	if err := l.sessions.Save(ctx, token, Session{UserID: account, Currency: ccy, GameID: p.GameVenKey}); err != nil {
		return nil, fmt.Errorf("pp: cache launch token failed: %w", err)
	}

	params := map[string]string{
		"secureLogin": cfg.SecureLogin, "symbol": p.GameVenKey, "language": iso639(l.catalog.Lang(ctx, Code, p.Language, "en")),
		"token": token, "externalPlayerId": account, "country": country, "currency": ccy, "platform": platform,
		"technology": "H5", "stylename": first(cfg.StyleName, cfg.SecureLogin),
	}
	if lobby := first(cfg.LobbyURL, p.BackUrl); lobby != "" {
		params["lobbyUrl"] = lobby
	}
	// cashierUrl: where the player goes when out of funds; the lobby link serves when none is configured.
	if cashier := first(cfg.CashierURL, p.BackUrl); cashier != "" {
		params["cashierUrl"] = cashier
	}
	params["hash"] = BuildHash(params, cfg.SecretKey)
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	_, raw, err := call.Do(ctx, l.http, "POST", strings.TrimRight(cfg.CasinoAPIURL, "/")+"/game/url/", []byte(form.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Cache-Control": "no-cache"})
	if err != nil {
		return nil, fmt.Errorf("pp: GameURL request failed: %w", err)
	}
	var r struct {
		Error       string `json:"error"`
		Description string `json:"description"`
		GameURL     string `json:"gameURL"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("pp: parse GameURL response: %w", err)
	}
	if r.Error != "0" && r.Error != "" {
		return nil, fmt.Errorf("pp: GameURL error=%s desc=%s", r.Error, r.Description)
	}
	if r.GameURL == "" {
		return nil, errors.New("pp: empty gameURL in response")
	}
	logx.WithContext(ctx).Infof("[login|pp|u=%s] launch ok game=%s", account, p.GameVenKey)
	return Rsp{Username: account, GameUrl: r.GameURL, Token: token}, nil
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
