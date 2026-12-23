// Package vg is the VG vendor: game launch, the player session it hands out, and request signing.
// Wallet callbacks are in internal/logic/vg.
package vg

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

const Code = "VG"

const (
	defaultLanguage = "zh-CN"
	defaultBetLimit = "A"
	DefaultTokenTTL = 60 * time.Minute
)

// Config is t_vendor_config.settings for VG.
type Config struct {
	APIBaseURL      string `json:"api_base_url"`
	Agent           string `json:"agent"`
	APIKey          string `json:"api_key"`
	Suffix          string `json:"suffix"`            // appended to the account to make VG's loginname
	DefaultBetLimit string `json:"default_betlimit"`  // e.g. "A"
	DefaultLanguage string `json:"default_language"`  // zh-CN / zh-TW / en / ko
	DefaultGameID   string `json:"default_game_id"`   // game used by callbacks that name none
	TokenTTLMinutes int    `json:"token_ttl_minutes"` // session lifetime, default 60
}

func (c *Config) Validate() error {
	if c.Agent == "" || c.APIKey == "" {
		return errors.New("agent and api_key are required")
	}
	return nil
}

func (c Config) TokenTTL() time.Duration {
	if c.TokenTTLMinutes > 0 {
		return time.Duration(c.TokenTTLMinutes) * time.Minute
	}
	return DefaultTokenTTL
}

// ---- signing --------------------------------------------------------------------------------------

// BuildSign is VG's signature: the parameter values ordered by key name, joined with no separator, the
// API key appended, md5 as lower-case hex. "sign" and "detail" are not part of it.
func BuildSign(params map[string]string, apiKey string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k != "" && k != "sign" && k != "detail" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(params[k])
	}
	b.WriteString(apiKey)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// VerifySign compares a received signature (hex, any case) in constant time.
func VerifySign(params map[string]string, apiKey, got string) bool {
	if got == "" || apiKey == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(BuildSign(params, apiKey)), []byte(strings.ToLower(got))) == 1
}

// ParamsFromJSON takes the flat fields of a JSON object that take part in the signature: strings as
// they are, numbers and booleans as their raw JSON text. Nested values, nulls and "detail" are left out.
func ParamsFromJSON(body []byte) (params map[string]string, sign string, err error) {
	var raw map[string]json.RawMessage
	if err = json.Unmarshal(body, &raw); err != nil {
		return nil, "", err
	}
	params = make(map[string]string, len(raw))
	for k, v := range raw {
		if k == "detail" {
			continue
		}
		if k == "sign" {
			if err = json.Unmarshal(v, &sign); err != nil {
				return nil, "", fmt.Errorf("vg: parse sign: %w", err)
			}
			continue
		}
		t := strings.TrimSpace(string(v))
		switch {
		case t == "" || t == "null":
		case t[0] == '"':
			var s string
			if json.Unmarshal(v, &s) == nil {
				params[k] = s
			}
		case t == "true" || t == "false":
			params[k] = t
		default:
			if _, e := strconv.ParseFloat(t, 64); e == nil {
				params[k] = t
			}
		}
	}
	return params, sign, nil
}

// ---- login names ----------------------------------------------------------------------------------

// BuildLoginName is the account in lower case plus the configured suffix (once).
func BuildLoginName(account, suffix string) string {
	account = strings.ToLower(strings.TrimSpace(account))
	suffix = strings.ToLower(strings.TrimSpace(suffix))
	if suffix == "" || strings.HasSuffix(account, suffix) {
		return account
	}
	return account + suffix
}

// StripSuffix reverses BuildLoginName.
func StripSuffix(loginName, suffix string) string {
	loginName = strings.TrimSpace(loginName)
	suffix = strings.ToLower(strings.TrimSpace(suffix))
	if suffix != "" && strings.HasSuffix(strings.ToLower(loginName), suffix) {
		return loginName[:len(loginName)-len(suffix)]
	}
	return loginName
}

// ---- sessions -------------------------------------------------------------------------------------

// KV is the slice of Redis the session store needs.
type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

// Session is what a launch remembers for the callbacks that carry its token.
type Session struct {
	UserID    string `json:"user_id"`    // platform account name, without suffix
	LoginName string `json:"login_name"` // VG loginname (account + suffix)
	Currency  string `json:"currency"`
	GameID    string `json:"game_id"`
}

// Sessions stores launch tokens under the legacy key, so tokens issued by either gateway are honoured by both.
type Sessions struct{ kv KV }

func NewSessions(kv KV) *Sessions { return &Sessions{kv: kv} }

func sessionKey(token string) string { return "wallet:vg:token:" + token }

func (s *Sessions) Save(ctx context.Context, token string, sess Session, ttl time.Duration) error {
	if token == "" {
		return errors.New("vg: empty token")
	}
	b, _ := json.Marshal(sess)
	return s.kv.Set(ctx, sessionKey(token), string(b), ttl)
}

// Find returns nil when the token is unknown or expired.
func (s *Sessions) Find(ctx context.Context, token string) (*Session, error) {
	v, ok, err := s.kv.Get(ctx, sessionKey(token))
	if err != nil || !ok {
		return nil, err
	}
	var sess Session
	if err := json.Unmarshal([]byte(v), &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

// Touch keeps a token alive by writing it again with a fresh lifetime.
func (s *Sessions) Touch(ctx context.Context, token string, sess *Session, ttl time.Duration) {
	_ = s.Save(ctx, token, *sess, ttl)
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
	GameUrl  string `json:"data"`
	Token    string `json:"token,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return r.Token }

type reply struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// MapLanguage reduces a platform language to VG's zh-CN / zh-TW / en / ko.
func MapLanguage(lang string) string {
	lang = strings.TrimSpace(lang)
	switch strings.ToLower(strings.ReplaceAll(lang, "_", "-")) {
	case "zh-cn", "zhcn", "cn", "zh":
		return "zh-CN"
	case "zh-tw", "zhtw", "tw":
		return "zh-TW"
	case "en", "en-us", "en-gb":
		return "en"
	case "ko", "ko-kr", "kr":
		return "ko"
	}
	return defaultLanguage
}

// post signs params and posts them as JSON to VG's merchant API, returning the decoded answer.
func (l *Launcher) post(ctx context.Context, cfg Config, path string, params map[string]string) (reply, []byte, error) {
	params["sign"] = BuildSign(params, cfg.APIKey)
	body, _ := json.Marshal(params)
	url := strings.TrimRight(strings.TrimSpace(cfg.APIBaseURL), "/") + "/" + path
	_, raw, err := call.PostJSON(ctx, l.http, url, body, nil)
	if err != nil {
		return reply{}, nil, fmt.Errorf("vg: %s: %w", path, err)
	}
	var r reply
	if err := json.Unmarshal(raw, &r); err != nil {
		return reply{}, raw, fmt.Errorf("vg: parse %s: %w body=%s", path, err, raw)
	}
	return r, raw, nil
}

// Launch registers the player (idempotent), stores a session token and signs the player in.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.APIBaseURL == "" {
		return nil, errors.New("vg: api_base_url not configured")
	}
	account := p.Username
	if account == "" {
		account = "user" + p.UserId
	}
	loginName := BuildLoginName(account, cfg.Suffix)

	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("vg: %w", err)
		}
	}
	fallbackLang := cfg.DefaultLanguage
	if fallbackLang == "" {
		fallbackLang = defaultLanguage
	}
	lang := MapLanguage(l.catalog.Lang(ctx, Code, p.Language, fallbackLang))
	betLimit := cfg.DefaultBetLimit
	if betLimit == "" {
		betLimit = defaultBetLimit
	}
	gameID := p.GameVenKey
	if gameID == "" {
		gameID = cfg.DefaultGameID
	}

	// 1000 = created, 5006 = already exists
	r, raw, err := l.post(ctx, cfg, "vg/sign-up", map[string]string{"agent": cfg.Agent, "betlimit": betLimit, "loginname": loginName})
	if err != nil {
		return nil, err
	}
	if r.Code != 1000 && r.Code != 5006 {
		return nil, fmt.Errorf("vg: sign-up code=%d msg=%s body=%s", r.Code, r.Message, raw)
	}

	tb := make([]byte, 16)
	if _, err := rand.Read(tb); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tb)
	if err := l.sessions.Save(ctx, token, Session{UserID: account, LoginName: loginName, Currency: ccy, GameID: gameID}, cfg.TokenTTL()); err != nil {
		return nil, fmt.Errorf("vg: cache launch token failed: %w", err)
	}

	in := map[string]string{"agent": cfg.Agent, "language": lang, "loginname": loginName, "token": token, "betlimit": betLimit}
	if p.BackUrl != "" {
		in["return_url"] = p.BackUrl
	}
	r, raw, err = l.post(ctx, cfg, "vg/sign-in", in)
	if err != nil {
		return nil, err
	}
	if r.Code != 1000 {
		return nil, fmt.Errorf("vg: sign-in code=%d msg=%s body=%s", r.Code, r.Message, raw)
	}
	var d struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || d.URL == "" {
		return nil, errors.New("vg: empty launch url")
	}
	logx.WithContext(ctx).Infof("[login|vg|u=%s] login ok loginname=%s game=%s", account, loginName, gameID)
	return Rsp{Username: account, GameUrl: d.URL, Token: token}, nil
}
