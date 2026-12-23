// Package dragongaming is the Dragon Gaming (Chronos) vendor: game launch and the session tokens its wallet callbacks carry.
// The callbacks are in internal/logic/dragongaming.
package dragongaming

import (
	"context"
	"crypto/rand"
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

const Code = "DRAGONGAMING"

// Config is t_vendor_config.settings for Dragon Gaming (same keys as the legacy gateway).
type Config struct {
	ApiKey     string `json:"api_key"`
	BaseAPIURL string `json:"base_api_url"`
}

func (c *Config) Validate() error { return nil }

// ---- sessions -------------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

// sessionTTL covers a normal play session.
const sessionTTL = 24 * time.Hour

// Session is what a launch token stands for. Dragon Gaming's get_session carries the token only, so this is the only way to
// know the player; the other callbacks check their account_id against it.
type Session struct {
	AccountID string `json:"account_id"`
	Username  string `json:"username"`
	Currency  string `json:"currency"`
	Country   string `json:"country"`
}

// Sessions stores launch tokens under the legacy key, so a token issued by either gateway is honoured by both.
type Sessions struct{ kv KV }

func NewSessions(kv KV) *Sessions { return &Sessions{kv: kv} }

func sessionKey(token string) string { return "wallet:dragongaming:session:" + token }

func (s *Sessions) Save(ctx context.Context, token string, sess Session) error {
	if token == "" {
		return errors.New("token is required")
	}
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

type Catalog interface {
	ValidateGame(ctx context.Context, venKey string) error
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
	Username  string `json:"username"`
	GameUrl   string `json:"game_url"`
	ExpiresIn int    `json:"expires_in"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type launchCtx struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Country  string `json:"country,omitempty"`
	Currency string `json:"currency"`
}

type launchReq struct {
	ApiKey     string    `json:"api_key"`
	SessionID  string    `json:"session_id"`
	Provider   string    `json:"provider"`
	GameType   string    `json:"game_type"`
	GameID     string    `json:"game_id"`
	Platform   string    `json:"platform"`
	Language   string    `json:"language"`
	AmountType string    `json:"amount_type"`
	LobbyURL   string    `json:"lobby_url,omitempty"`
	DepositURL string    `json:"deposit_url,omitempty"`
	Context    launchCtx `json:"context"`
}

// Launch mints the session token Dragon Gaming echoes on every callback, caches it, and asks POST /games/game-launch/ for the
// game url. game_ven_key is "<game_type>-<game_id>" in Dragon Gaming's own id space.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" || cfg.ApiKey == "" {
		return nil, errors.New("dragongaming: base_api_url / api_key not configured")
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("dragongaming: %w", err)
		}
	}
	platform := "desktop"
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
	token := hex.EncodeToString(nb)

	// our internal game_id must never go to Dragon Gaming; fall back to a slots guess only when the catalog gave no key
	gameType, gameID := "slots", strconv.FormatInt(p.GameId, 10)
	if idx := strings.LastIndex(p.GameVenKey, "-"); idx > 0 {
		gameType, gameID = p.GameVenKey[:idx], p.GameVenKey[idx+1:]
	}
	if err := l.catalog.ValidateGame(ctx, p.GameVenKey); err != nil {
		return nil, fmt.Errorf("dragongaming: %w", err)
	}
	body, err := json.Marshal(launchReq{
		ApiKey: cfg.ApiKey, SessionID: token, Provider: "dragongaming", GameType: gameType, GameID: gameID, Platform: platform,
		Language: lang, AmountType: "real", LobbyURL: p.BackUrl, Context: launchCtx{ID: p.UserId, Username: p.UserId, Currency: ccy},
	})
	if err != nil {
		return nil, fmt.Errorf("dragongaming: marshal request failed: %w", err)
	}
	// The session must be cached BEFORE the call: Dragon Gaming validates it by calling get_session / get_balance back
	// while it handles this very request.
	if err := l.sessions.Save(ctx, token, Session{AccountID: p.UserId, Username: p.UserId, Currency: ccy}); err != nil {
		return nil, fmt.Errorf("dragongaming: cache session failed: %w", err)
	}
	url := strings.TrimRight(cfg.BaseAPIURL, "/") + "/games/game-launch/"
	_, raw, err := call.PostJSON(ctx, l.http, url, body, nil)
	if err != nil {
		return nil, fmt.Errorf("dragongaming: game-launch request failed: %w", err)
	}
	var resp struct {
		Result *struct {
			LaunchURL string `json:"launch_url"`
		} `json:"result"`
		Error       int `json:"error"`
		ErrorDetail *struct {
			Message string `json:"message"`
		} `json:"error_detail"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		logx.WithContext(ctx).Errorf("[login|dragongaming|u=%s] unmarshal game-launch response failed: %v, body: %s", p.UserId, err, raw)
		return nil, fmt.Errorf("dragongaming: parse response failed: %w", err)
	}
	if resp.Error == 1 || resp.Result == nil || resp.Result.LaunchURL == "" {
		msg := "empty launch_url in response"
		if resp.ErrorDetail != nil {
			msg = resp.ErrorDetail.Message
		}
		return nil, fmt.Errorf("dragongaming: vendor error: %s", msg)
	}
	return Rsp{Username: p.UserId, GameUrl: resp.Result.LaunchURL}, nil
}
