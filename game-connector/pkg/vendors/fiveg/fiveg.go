// Package fiveg is the 5G vendor: game launch and the access tokens its wallet callbacks carry. The callbacks are in
// internal/logic/fiveg.
package fiveg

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
)

const Code = "5G"

// Config is t_vendor_config.settings for 5G (same keys as the legacy gateway).
type Config struct {
	HostID     string `json:"host_id"`
	BaseAPIURL string `json:"base_api_url"`
}

func (c *Config) Validate() error { return nil }

// ---- sessions -------------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

const sessionTTL = 8 * time.Hour

// Session is the player an access_token stands for.
type Session struct {
	Username string `json:"u"`
	Currency string `json:"c"`
}

// Sessions stores access tokens under the legacy key, so a token issued by either gateway is honoured by both.
type Sessions struct{ kv KV }

func NewSessions(kv KV) *Sessions { return &Sessions{kv: kv} }

func sessionKey(token string) string { return "wallet:5g:session:" + token }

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

func (s *Sessions) Delete(ctx context.Context, token string) error {
	return s.kv.Del(ctx, sessionKey(token))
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

// Launch stores an access token for the player and builds the launch link; 5G's launch is a redirect, there is no call to it.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	switch {
	case cfg.HostID == "":
		return nil, errors.New("5g: host_id not configured")
	case cfg.BaseAPIURL == "":
		return nil, errors.New("5g: base_api_url not configured")
	case p.GameVenKey == "":
		return nil, errors.New("5g: game_ven_key (game_id) is required")
	}
	lang := p.Language
	if lang == "" {
		lang = "en-US"
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("5g: %w", err)
		}
	}
	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(nb)
	if err := l.sessions.Save(ctx, token, Session{Username: p.UserId, Currency: ccy}); err != nil {
		return nil, fmt.Errorf("5g: store session failed: %w", err)
	}
	q := url.Values{}
	q.Set("host_id", cfg.HostID)
	q.Set("game_id", p.GameVenKey)
	q.Set("lang", lang)
	q.Set("access_token", token)
	if p.BackUrl != "" {
		q.Set("return_url", p.BackUrl)
	}
	return Rsp{Username: p.UserId, GameUrl: strings.TrimRight(cfg.BaseAPIURL, "/") + "/launch/?" + q.Encode()}, nil
}
