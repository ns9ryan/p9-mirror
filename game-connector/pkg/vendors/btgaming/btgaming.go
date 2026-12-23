// Package btgaming is the BTgaming vendor: game launch, request signing and the settlement sweeper.
// Wallet callbacks are in internal/logic/btgaming.
//
// BTgaming is a single-wallet ("seamless") vendor. It calls /btgaming/get_user_balance and /btgaming/transfer
// (transfer_type start = bet, end = settle, refund = cancel, reward = standalone bonus), authenticated by an
// MD5 auth_code and an IP allowlist. We call it for the game URL (check_code) and for the settled-bet history.
package btgaming

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "BTGAMING"

// Config is t_vendor_config.settings for BTGAMING.
type Config struct {
	APIBaseURL   string   `json:"api_base_url"`  // BTgaming's API domain (outbound)
	AccountID    string   `json:"account_id"`    // our vendor number
	Md5Key       string   `json:"md5_key"`       // key of the transfer API's auth_code
	SecurityCode string   `json:"security_code"` // key of the game API's check_code
	DefaultLang  string   `json:"default_lang"`  // default "en"
	Routing      string   `json:"routing"`       // "world" (default) | "zh-cn" | "id"
	AllowedIPs   []string `json:"allowed_ips"`   // callers allowed; empty = anyone
}

func (c *Config) Validate() error {
	if c.Md5Key == "" {
		return errors.New("md5_key is required")
	}
	return nil
}

func LoadConfig(ctx context.Context, s *vendorcfg.Store) (Config, error) {
	return vendorcfg.Load[Config](ctx, s, Code)
}

// IPAllowed: an empty list lets everyone in (legacy).
func (c Config) IPAllowed(ip string) bool {
	return len(c.AllowedIPs) == 0 || slices.Contains(c.AllowedIPs, ip)
}

// UTCMinus4 is BTgaming's clock: its reply times and its history window are US-Eastern, and it refuses others.
var UTCMinus4 = time.FixedZone("UTC-4", -4*3600)

// AuthCode is the auth_code of a callback: the body's fields (minus trans_details, betform_details and
// auth_code) sorted by key as "k=v" joined by "&", then "&" and the md5 key; md5 as lower-case hex.
// It is computed from the raw body, so numbers print the way Go prints them (like the legacy gateway).
func AuthCode(md5Key string, body []byte) string {
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		switch k {
		case "trans_details", "betform_details", "auth_code":
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + fmt.Sprintf("%v", m[k])
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + "&" + md5Key))
	return hex.EncodeToString(sum[:])
}

// AuthOK compares in constant time. A body that is not a JSON object never matches.
func AuthOK(md5Key string, body []byte, given string) bool {
	want := AuthCode(md5Key, body)
	return want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(given)) == 1
}

// CheckCode signs a call to BTgaming: md5 of "security_code=<code>" and the sorted "&k=v" of the params.
func CheckCode(securityCode string, params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("security_code=" + securityCode)
	for _, k := range keys {
		b.WriteString("&" + k + "=" + params[k])
	}
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// ---- launch ---------------------------------------------------------------------------------------

type Launcher struct {
	cfg  *vendorcfg.Store
	http call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type loginReq struct {
	AccountID string `json:"account_id"`
	Username  string `json:"username"`
	GameCode  string `json:"game_code"`
	Lang      string `json:"lang"`
	Device    string `json:"device"`
	Routing   string `json:"routing"`
	CurType   int    `json:"cur_type"`
	Demo      bool   `json:"demo"`
	BackURL   string `json:"back_url,omitempty"`
	CheckCode string `json:"check_code"`
}

// Launch asks BTgaming for the game URL. BTgaming creates the player on first launch, so there is no register call.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	cfg, err := LoadConfig(ctx, l.cfg)
	if err != nil {
		return nil, err
	}
	if cfg.APIBaseURL == "" || cfg.AccountID == "" || cfg.SecurityCode == "" {
		return nil, errors.New("btgaming: api_base_url/account_id/security_code not configured")
	}
	p := req.Param
	username := p.Username
	if username == "" {
		username = "user" + p.UserId
	}
	gameCode := strings.TrimSpace(p.GameVenKey)
	if gameCode == "" {
		return nil, errors.New("btgaming: game_ven_key (game_code) is required")
	}
	lang := first(p.Language, cfg.DefaultLang, "en")
	routing := first(cfg.Routing, "world")
	device := "desktop"
	if p.DeviceType >= 2 {
		device = "mobile"
	}
	sign := map[string]string{
		"account_id": cfg.AccountID, "username": username, "game_code": gameCode, "lang": lang,
		"device": device, "routing": routing, "cur_type": "1", "demo": "false",
	}
	if p.BackUrl != "" {
		sign["back_url"] = p.BackUrl
	}
	body, _ := json.Marshal(loginReq{
		AccountID: cfg.AccountID, Username: username, GameCode: gameCode, Lang: lang, Device: device, Routing: routing,
		CurType: 1, BackURL: p.BackUrl, CheckCode: CheckCode(cfg.SecurityCode, sign),
	})
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.APIBaseURL, "/")+"/agent/user_login", body,
		map[string]string{"Accept": "application/json"})
	if err != nil {
		return nil, fmt.Errorf("btgaming: user_login: %w", err)
	}
	var r struct {
		Status struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"status"`
		Data struct {
			GameURL string `json:"game_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("btgaming: parse user_login: %w body=%s", err, raw)
	}
	if r.Status.Code != 1000 {
		return nil, fmt.Errorf("btgaming: user_login failed code=%d msg=%s", r.Status.Code, r.Status.Message)
	}
	if r.Data.GameURL == "" {
		return nil, errors.New("btgaming: empty game_url in user_login response")
	}
	logx.WithContext(ctx).Infof("[login|btgaming|u=%s] launch ok game=%s device=%s", username, gameCode, device)
	return Rsp{Username: username, GameUrl: r.Data.GameURL}, nil
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
