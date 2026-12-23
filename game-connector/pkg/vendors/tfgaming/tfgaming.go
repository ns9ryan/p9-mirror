// Package tfgaming is the TFGaming (esports) vendor: game launch and the session behind its member token. Its wallet
// callbacks are in internal/logic/tfgaming.
package tfgaming

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "TFGAMING"

// HostKey is the host the shared /transfer path is told apart by ("tfgaming.vendor.prod" -> "tfgaming.vendor").
const HostKey = "tfgaming.vendor"

// GameKey is the one game every TFGaming order is booked under (it has to exist in t_game for TFGaming).
const GameKey = "tf_esports"

// Config is t_vendor_config.settings for TFGaming (same keys as the legacy gateway).
type Config struct {
	BaseAPIURL        string `json:"base_api_url"`  // the launch host
	PublicToken       string `json:"public_token"`  // the auth parameter of the launch
	PrivateToken      string `json:"private_token"` // the Authorization of TFGaming's wallet calls
	OperatorID        string `json:"operator_id"`
	CallbackAuthToken string `json:"callback_auth_token"` // the Authorization of TFGaming's /token/validate
}

func (c *Config) Validate() error {
	if c.PrivateToken == "" {
		return errors.New("private_token is required")
	}
	return nil
}

// Authorized compares an Authorization header with the expected token in constant time; an empty token never matches.
func Authorized(got, expected string) bool {
	return expected != "" && subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

// ---- sessions -------------------------------------------------------------------------------------

// KV is the slice of Redis the session store needs.
type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

const sessionTTL = time.Hour

// Sessions binds the member token a launch hands out to the player, so /token/validate can find them. The key and
// JSON are the legacy ones, so a token issued by either gateway is honoured by both.
type Sessions struct{ kv KV }

func NewSessions(kv KV) *Sessions { return &Sessions{kv: kv} }

func sessionKey(token string) string { return "wallet:tfgaming:session:" + token }

func (s *Sessions) Save(ctx context.Context, token, username string) error {
	b, _ := json.Marshal(map[string]string{"u": username})
	return s.kv.Set(ctx, sessionKey(token), string(b), sessionTTL)
}

// Find returns "" when the token is unknown or expired.
func (s *Sessions) Find(ctx context.Context, token string) (string, error) {
	v, ok, err := s.kv.Get(ctx, sessionKey(token))
	if err != nil || !ok {
		return "", err
	}
	var sess struct {
		U string `json:"u"`
	}
	if err := json.Unmarshal([]byte(v), &sess); err != nil {
		return "", err
	}
	return sess.U, nil
}

// ---- launch ---------------------------------------------------------------------------------------

type Launcher struct {
	cfg      *vendorcfg.Store
	sessions *Sessions
	http     call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, s *Sessions, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, sessions: s, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway: the url is under game_url).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch asks TFGaming for the iframe launch url and adds a member token of ours, which TFGaming echoes back on
// /token/validate to name the player. game_ven_key "lootbox" asks for the lootbox launch instead of esports.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" || cfg.PublicToken == "" {
		return nil, errors.New("tfgaming: base_api_url/public_token not configured")
	}
	path := "/api/v4/launch/url/?auth=" + url.QueryEscape(cfg.PublicToken)
	if p.GameVenKey == "lootbox" {
		path += "&lootbox=true"
	}
	_, raw, err := call.Do(ctx, l.http, "GET", strings.TrimRight(cfg.BaseAPIURL, "/")+path, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("tfgaming: launch url request failed: %w", err)
	}
	var r struct {
		LaunchURL string `json:"launch_url"`
	}
	if err := json.Unmarshal(raw, &r); err != nil || r.LaunchURL == "" {
		return nil, fmt.Errorf("tfgaming: invalid launch url response: %s", raw)
	}
	tb := make([]byte, 16)
	if _, err := rand.Read(tb); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tb)
	if err := l.sessions.Save(ctx, token, p.UserId); err != nil {
		return nil, fmt.Errorf("tfgaming: store session failed: %w", err)
	}
	sep := "?"
	if strings.Contains(r.LaunchURL, "?") {
		sep = "&"
	}
	logx.WithContext(ctx).Infof("[login|tfgaming|u=%s] login ok", p.UserId)
	return Rsp{Username: p.UserId, GameUrl: fmt.Sprintf("%s%sauth=%s&token=%s", r.LaunchURL, sep, url.QueryEscape(cfg.PublicToken), token)}, nil
}
