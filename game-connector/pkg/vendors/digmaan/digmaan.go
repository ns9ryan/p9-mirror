// Package digmaan is the Digmaan (cockfight) vendor: game launch, and the launch state the callbacks and the launch
// page need. Its wallet callbacks are in internal/logic/digmaan.
//
// Digmaan talks form or JSON to us and answers XML; our own calls to it are form posts answered in XML.
package digmaan

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

const Code = "DIGMAAN"

// Config is t_vendor_config.settings for Digmaan (same keys as the legacy gateway).
type Config struct {
	ApiKey          string `json:"api_key"`
	AgentCode       string `json:"agent_code"`
	ApiURL          string `json:"api_url"`
	WebGameURL      string `json:"web_game_url"`
	MobileGameURL   string `json:"mobile_game_url"`
	LaunchPublicURL string `json:"launch_public_url"` // our public base for /digmaan/launch
	DefaultCurrency string `json:"default_currency"`
	DefaultOddsType string `json:"default_odds_type"` // EU, MY or HK
}

func (c *Config) Validate() error {
	if c.ApiKey == "" || c.AgentCode == "" {
		return errors.New("api_key and agent_code are required")
	}
	return nil
}

// CredsOK checks the api_key and agent_code of a callback in constant time.
func (c Config) CredsOK(apiKey, agentCode string) bool {
	return subtle.ConstantTimeCompare([]byte(apiKey), []byte(c.ApiKey)) == 1 && subtle.ConstantTimeCompare([]byte(agentCode), []byte(c.AgentCode)) == 1
}

// Currency is the currency of Digmaan's orders: the configured default, PHP when there is none.
func (c Config) Currency() string {
	if c.DefaultCurrency != "" {
		return c.DefaultCurrency
	}
	return "PHP"
}

// ---- launch state ---------------------------------------------------------------------------------

const (
	launchTTL     = 5 * time.Minute
	playerGameTTL = 24 * time.Hour
)

// LaunchPayload is what the one-time launch page posts to Digmaan.
type LaunchPayload struct {
	SessionID string `json:"session_id"`
	LoginID   string `json:"login_id"`
	Lang      string `json:"lang"`
	ActionURL string `json:"action_url"`
}

// State keeps the launch tokens and the game each player launched, under the legacy keys.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

func launchKey(token string) string     { return "wallet:digmaan:launch:" + token }
func playerGameKey(login string) string { return "wallet:digmaan:player:game:" + login }

func (s *State) SaveLaunch(ctx context.Context, token string, p LaunchPayload) error {
	b, _ := json.Marshal(p)
	return s.rds.SetexCtx(ctx, launchKey(token), string(b), int(launchTTL.Seconds()))
}

// TakeLaunch returns the launch payload and removes it (the page works once). nil when unknown or expired.
func (s *State) TakeLaunch(ctx context.Context, token string) (*LaunchPayload, error) {
	v, err := s.rds.GetCtx(ctx, launchKey(token))
	if err != nil || v == "" {
		return nil, err
	}
	var p LaunchPayload
	if err := json.Unmarshal([]byte(v), &p); err != nil {
		return nil, err
	}
	_, _ = s.rds.DelCtx(ctx, launchKey(token))
	return &p, nil
}

// SavePlayerGame remembers the game key of a launch: Digmaan's wallet calls do not name the game.
func (s *State) SavePlayerGame(ctx context.Context, login, gameKey string) error {
	return s.rds.SetexCtx(ctx, playerGameKey(login), gameKey, int(playerGameTTL.Seconds()))
}

// PlayerGame is the game key of the player's last launch, "" when none.
func (s *State) PlayerGame(ctx context.Context, login string) string {
	v, _ := s.rds.GetCtx(ctx, playerGameKey(login))
	return v
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	ValidateGame(ctx context.Context, venKey string) error
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	state   *State
	http    call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, s *State, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, state: s, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username  string `json:"username"`
	GameUrl   string `json:"game_url"`
	ExpiresIn int    `json:"expires_in"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

func normalizeOddsType(v string) string {
	switch t := strings.ToUpper(strings.TrimSpace(v)); t {
	case "EU", "MY", "HK":
		return t
	}
	return "EU"
}

func mapLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "", "en", "en-us":
		return "en-US"
	case "zh", "zh-cn", "cn":
		return "zh-CN"
	case "zh-tw", "tw":
		return "zh-TW"
	case "vi", "vi-vn":
		return "vi-VN"
	case "th", "th-th":
		return "th-TH"
	case "id", "id-id":
		return "id-ID"
	case "ko", "ko-kr":
		return "ko-KR"
	case "es", "es-es":
		return "es-ES"
	}
	if strings.Contains(lang, "-") {
		return lang
	}
	return "en-US"
}

// Launch asks Digmaan for a session id and hands out a one-time launch page url that posts it to the game.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	switch {
	case cfg.ApiURL == "":
		return nil, errors.New("digmaan: api_url not configured")
	case cfg.LaunchPublicURL == "":
		return nil, errors.New("digmaan: launch_public_url not configured")
	case cfg.WebGameURL == "" || cfg.MobileGameURL == "":
		return nil, errors.New("digmaan: web_game_url / mobile_game_url not configured")
	}
	loginID := p.UserId
	if loginID == "" {
		loginID = p.Username
	}
	if loginID == "" {
		return nil, errors.New("digmaan: user_id is required")
	}
	if len(loginID) > 20 {
		return nil, errors.New("digmaan: login_id max length is 20")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("digmaan: game_ven_key is required")
	}
	if err := l.catalog.ValidateGame(ctx, p.GameVenKey); err != nil {
		return nil, fmt.Errorf("digmaan: invalid game_ven_key %q: %w", p.GameVenKey, err)
	}
	if err := l.state.SavePlayerGame(ctx, loginID, p.GameVenKey); err != nil {
		return nil, fmt.Errorf("digmaan: store player game key failed: %w", err)
	}
	name := p.Username
	if name == "" {
		name = loginID
	}
	if len(name) > 20 {
		name = name[:20]
	}
	form := url.Values{"api_key": {cfg.ApiKey}, "agent_code": {cfg.AgentCode}, "login_id": {loginID}, "name": {name}, "odds_type": {normalizeOddsType(cfg.DefaultOddsType)}}
	_, raw, err := call.Do(ctx, l.http, "POST", strings.TrimRight(cfg.ApiURL, "/")+"/get_session_id.aspx", []byte(form.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return nil, fmt.Errorf("digmaan: get_session_id: %w", err)
	}
	var r struct {
		StatusCode string `xml:"status_code"`
		StatusText string `xml:"status_text"`
		SessionID  string `xml:"session_id"`
	}
	if err := xml.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("digmaan: parse get_session_id: %w body=%s", err, raw)
	}
	if r.StatusCode != "00" || r.SessionID == "" {
		return nil, fmt.Errorf("digmaan: get_session_id failed code=%s text=%s", r.StatusCode, r.StatusText)
	}
	action := strings.TrimRight(cfg.WebGameURL, "/") + "/api/auth_login.aspx"
	if p.DeviceType >= 2 {
		action = strings.TrimRight(cfg.MobileGameURL, "/") + "/api/cash/auth"
	}
	tb := make([]byte, 16)
	if _, err := rand.Read(tb); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tb)
	if err := l.state.SaveLaunch(ctx, token, LaunchPayload{SessionID: r.SessionID, LoginID: loginID, Lang: mapLang(p.Language), ActionURL: action}); err != nil {
		return nil, fmt.Errorf("digmaan: store launch token failed: %w", err)
	}
	logx.WithContext(ctx).Infof("[login|digmaan|u=%s] login ok", loginID)
	return Rsp{Username: loginID, GameUrl: strings.TrimRight(cfg.LaunchPublicURL, "/") + "/digmaan/launch?t=" + token, ExpiresIn: int(launchTTL.Seconds())}, nil
}
