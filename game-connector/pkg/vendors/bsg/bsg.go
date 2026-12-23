// Package bsg is the BSG (Backseat) vendor: game launch, the launch sessions its wallet callbacks check, and the request
// signature (the same one signs our calls and verifies theirs). The callbacks are in internal/logic/bsg.
package bsg

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "BSG"

// Config is t_vendor_config.settings for BSG (same keys as the legacy gateway).
type Config struct {
	PublicKey     string `json:"public_key"`
	PrivateKey    string `json:"private_key"`
	WalletBaseURL string `json:"wallet_base_url"` // the exact base URL given to Backseat for the wallet callbacks
	GamesBaseURL  string `json:"games_base_url"`
	// SignBaseURL is the real URL Backseat verifies our signature against, when GamesBaseURL is a proxy that rewrites the
	// path; empty means sign GamesBaseURL itself.
	SignBaseURL string `json:"sign_base_url"`
	OperatorID  string `json:"operator_id"`
	BrandID     string `json:"brand_id"`
}

func (c *Config) Validate() error { return nil }

// Signature is hex(HMAC-SHA256(privateKey, "<METHOD>\n<uri>\n<UPPER hex MD5(body)>")).
func Signature(privateKey, method, uri string, body []byte) string {
	sum := md5.Sum(body)
	mac := hmac.New(sha256.New, []byte(privateKey))
	mac.Write([]byte(method + "\n" + uri + "\n" + strings.ToUpper(hex.EncodeToString(sum[:]))))
	return hex.EncodeToString(mac.Sum(nil))
}

// Auth error codes of a callback.
const (
	ErrInvalidPublicKey = "ERROR_INVALID_PUBLIC_KEY"
	ErrInvalidSignature = "ERROR_INVALID_SIGNATURE"
)

// Verify checks the Public-Key and Signature headers of a callback to path. The uri that was signed is the configured wallet
// base url plus the path, since Backseat signs the URL it was told to call, not the one we see. It returns the error code
// to answer with, or "" when the call is genuine.
func (c Config) Verify(publicKey, signature, method, path string, body []byte) string {
	if publicKey == "" || publicKey != c.PublicKey {
		return ErrInvalidPublicKey
	}
	if signature == "" || c.PrivateKey == "" {
		return ErrInvalidSignature
	}
	uri := strings.TrimRight(c.WalletBaseURL, "/") + path
	if !hmac.Equal([]byte(Signature(c.PrivateKey, method, uri, body)), []byte(signature)) {
		return ErrInvalidSignature
	}
	return ""
}

// ---- sessions -------------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

const sessionTTL = 4 * time.Hour

// Session is what a launch sessionId stands for. Backseat echoes it on every wallet callback and withdraw needs a live one.
type Session struct {
	PlayerID string `json:"player_id"`
	Currency string `json:"currency"`
}

// Sessions stores launch sessions under the legacy key, so one made by either gateway is honoured by both.
type Sessions struct{ kv KV }

func NewSessions(kv KV) *Sessions { return &Sessions{kv: kv} }

func sessionKey(id string) string { return "bsg:session:" + id }

func (s *Sessions) Save(ctx context.Context, id string, sess Session) error {
	if id == "" {
		return errors.New("session id is required")
	}
	b, _ := json.Marshal(sess)
	return s.kv.Set(ctx, sessionKey(id), string(b), sessionTTL)
}

// Find returns nil when the session is unknown or expired.
func (s *Sessions) Find(ctx context.Context, id string) (*Session, error) {
	v, ok, err := s.kv.Get(ctx, sessionKey(id))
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
	http     call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, s *Sessions, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, sessions: s, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type gameURLReq struct {
	BrandId    string `json:"brandId,omitempty"`
	Country    string `json:"country"`
	Currency   string `json:"currency"`
	GameId     string `json:"gameId"`
	Ip         string `json:"ip,omitempty"`
	LobbyUrl   string `json:"lobbyUrl,omitempty"`
	Locale     string `json:"locale"`
	Mode       string `json:"mode"`
	Platform   string `json:"platform"`
	PlayerId   string `json:"playerId"`
	SessionId  string `json:"sessionId"`
	OperatorId string `json:"operatorId"`
}

const gameURLPath = "/game/url"

// Launch saves a launch session and asks Backseat's POST /game/url for the game url. game_ven_key is Backseat's gameId.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	switch {
	case cfg.GamesBaseURL == "":
		return nil, errors.New("bsg: games_base_url not configured")
	case cfg.PublicKey == "" || cfg.PrivateKey == "":
		return nil, errors.New("bsg: public_key / private_key not configured")
	case cfg.OperatorID == "":
		return nil, errors.New("bsg: operator_id not configured")
	case cfg.BrandID == "":
		return nil, errors.New("bsg: brand_id not configured")
	case p.GameVenKey == "":
		return nil, errors.New("bsg: game_ven_key not set")
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("bsg: %w", err)
		}
	}
	platform := "web"
	if p.DeviceType >= 2 {
		platform = "mobile"
	}
	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return nil, err
	}
	sessionID := hex.EncodeToString(nb)
	if err := l.sessions.Save(ctx, sessionID, Session{PlayerID: p.UserId, Currency: ccy}); err != nil {
		return nil, fmt.Errorf("bsg: save session failed: %w", err)
	}
	// no per-request geo signal reaches here; "XX" (unknown) is an ISO code the vendor allows
	body, err := json.Marshal(gameURLReq{
		BrandId: cfg.BrandID, Country: "XX", Currency: ccy, GameId: p.GameVenKey, Ip: p.Ip, LobbyUrl: p.BackUrl, Locale: lang,
		Mode: "wallet", Platform: platform, PlayerId: p.UserId, SessionId: sessionID, OperatorId: cfg.OperatorID,
	})
	if err != nil {
		return nil, fmt.Errorf("bsg: marshal request failed: %w", err)
	}
	apiURL := strings.TrimRight(cfg.GamesBaseURL, "/") + gameURLPath
	signURL := apiURL
	if cfg.SignBaseURL != "" {
		signURL = strings.TrimRight(cfg.SignBaseURL, "/") + gameURLPath
	}
	_, raw, err := call.PostJSON(ctx, l.http, apiURL, body, map[string]string{
		"Public-Key": cfg.PublicKey, "Signature": Signature(cfg.PrivateKey, "POST", signURL, body),
	})
	if err != nil {
		return nil, fmt.Errorf("bsg: game/url request failed: %w", err)
	}
	var resp struct {
		Url     string `json:"url"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		logx.WithContext(ctx).Errorf("[login|bsg|u=%s] unmarshal game/url response failed: %v, body: %s", p.UserId, err, raw)
		return nil, fmt.Errorf("bsg: parse response failed: %w", err)
	}
	if resp.Code != "" {
		return nil, fmt.Errorf("bsg: vendor error code=%s message=%s", resp.Code, resp.Message)
	}
	if resp.Url == "" {
		return nil, errors.New("bsg: empty url in response")
	}
	return Rsp{Username: p.UserId, GameUrl: resp.Url}, nil
}
