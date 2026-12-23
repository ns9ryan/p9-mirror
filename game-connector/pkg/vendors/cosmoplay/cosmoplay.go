// Package cosmoplay is the Cosmoplay (slots) vendor: game launch, the session behind its launch token, and the JWT
// its hooks carry. Its wallet hooks are in internal/logic/cosmoplay.
package cosmoplay

import (
	"context"
	"crypto/rand"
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

	"github.com/golang-jwt/jwt/v5"
	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "COSMOPLAY"

// Config is t_vendor_config.settings for Cosmoplay (same keys as the legacy gateway).
type Config struct {
	H5ServerURL   string `json:"h5_server_url"`   // the game's H5 host
	PartnerCode   string `json:"partner_code"`    // the prefix of every PlayerID
	JwtSecret     string `json:"jwt_secret"`      // the HS256 secret of the hooks' bearer token
	GameUrlSuffix string `json:"game_url_suffix"` // a raw query tail added to the launch url, e.g. "&sd=gs-sl"
}

func (c *Config) Validate() error {
	if c.JwtSecret == "" {
		return errors.New("jwt_secret is required")
	}
	return nil
}

// VerifyBearer checks an Authorization header: "Bearer <JWT>" signed HS256 with the secret.
func (c Config) VerifyBearer(header string) bool {
	tok, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || c.JwtSecret == "" {
		return false
	}
	_, err := jwt.ParseWithClaims(tok, jwt.MapClaims{}, func(*jwt.Token) (any, error) { return []byte(c.JwtSecret), nil },
		jwt.WithValidMethods([]string{"HS256"}))
	return err == nil
}

// PlayerAccount turns a PlayerID ("<partner_code>-<id>") into the platform account name ("user<id>").
func PlayerAccount(playerID string) (string, bool) {
	i := strings.LastIndex(playerID, "-")
	if i < 0 || i == len(playerID)-1 {
		return "", false
	}
	return AccountOf(playerID[i+1:]), true
}

// AccountOf is the platform account name of a player id: "user<id>" ("user0" when it is not a number).
func AccountOf(id string) string {
	n := int64(0)
	for _, ch := range id {
		if ch < '0' || ch > '9' {
			n = 0
			break
		}
		n = n*10 + int64(ch-'0')
	}
	return fmt.Sprintf("user%d", n)
}

// ---- sessions -------------------------------------------------------------------------------------

// KV is the slice of Redis the session store needs.
type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

// Session is what a launch remembers for the auth-check hook that carries its token.
type Session struct {
	Username string `json:"u"`
	Currency string `json:"c"`
	PlayerID string `json:"p"`
}

const sessionTTL = 8 * time.Hour

// Sessions stores launch tokens under the legacy key, so a token issued by either gateway is honoured by both.
type Sessions struct{ kv KV }

func NewSessions(kv KV) *Sessions { return &Sessions{kv: kv} }

func sessionKey(token string) string { return "wallet:cosmoplay:session:" + token }

func (s *Sessions) Save(ctx context.Context, token string, sess Session) error {
	b, _ := json.Marshal(sess)
	return s.kv.Set(ctx, sessionKey(token), string(b), sessionTTL)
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

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg      *vendorcfg.Store
	cur      Currencies
	sessions *Sessions
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, s *Sessions) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, sessions: s}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch stores a session for the player and builds the game url; Cosmoplay calls back with the token (atk) to
// check it. There is no call to Cosmoplay here.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	switch {
	case cfg.H5ServerURL == "":
		return nil, errors.New("cosmoplay: h5_server_url not configured")
	case cfg.PartnerCode == "":
		return nil, errors.New("cosmoplay: partner_code not configured")
	case p.GameVenKey == "":
		return nil, errors.New("cosmoplay: game_ven_key (gid) is required")
	}
	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("cosmoplay: %w", err)
		}
	}
	playerID := cfg.PartnerCode + "-" + p.UserId
	tb := make([]byte, 16)
	if _, err := rand.Read(tb); err != nil {
		return nil, err
	}
	atk := hex.EncodeToString(tb)
	if err := l.sessions.Save(ctx, atk, Session{Username: p.UserId, Currency: ccy, PlayerID: playerID}); err != nil {
		return nil, fmt.Errorf("cosmoplay: store session failed: %w", err)
	}
	q := url.Values{"pid": {playerID}, "gid": {p.GameVenKey}, "atk": {atk}, "lang": {lang}}
	if p.BackUrl != "" {
		q.Set("url", p.BackUrl)
	}
	logx.WithContext(ctx).Infof("[login|cosmoplay|u=%s] login ok player=%s game=%s", p.UserId, playerID, p.GameVenKey)
	return Rsp{Username: p.UserId, GameUrl: strings.TrimRight(cfg.H5ServerURL, "/") + "/?" + q.Encode() + cfg.GameUrlSuffix}, nil
}
