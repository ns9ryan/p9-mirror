// Package predix is the Predix vendor: game launch (and the widget token), the request signature of its agent API, and the
// replay guard of its callbacks. The callbacks are in internal/logic/predix.
package predix

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

const Code = "PREDIX"

// HostKey is the host the shared /wallet/* paths are told apart by ("predix.vendor.prod" -> "predix.vendor").
const HostKey = "predix.vendor"

// GameKey is the t_game.ven_key every Predix order is booked under.
const GameKey = "gm_001"

// Config is t_vendor_config.settings for Predix (same keys as the legacy gateway).
type Config struct {
	ApiKey        string `json:"api_key"`
	SecurityKey   string `json:"security_key"`
	BaseAPIURL    string `json:"base_api_url"`
	BaseGameURL   string `json:"base_game_url"`
	Prefix        string `json:"prefix"` // the account prefix of the launch, echoed back by every callback
	WidgetBaseURL string `json:"widget_base_url"`
}

func (c *Config) Validate() error { return nil }

// RemovePrefix strips the launch prefix from a callback's account, to get our account.
func (c Config) RemovePrefix(account string) string { return strings.TrimPrefix(account, c.Prefix) }

// window is how far x-timestamp may be from our clock, and how long a nonce is remembered.
const window = 300

// Signature is hex(HMAC-SHA256(key, METHOD + path + timestamp + nonce + body)).
func Signature(key, method, path, timestamp, nonce string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(strings.ToUpper(method) + path + timestamp + nonce))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// Guard checks callbacks: the timestamp window, a nonce not used before in the window, and the signature of the exact bytes.
type Guard struct{ rds *redis.Redis }

func NewGuard(rds *redis.Redis) *Guard { return &Guard{rds: rds} }

// Verify returns whether the callback is genuine. The nonce is burned even when the signature is wrong, as before.
func (g *Guard) Verify(ctx context.Context, key, method, path, timestamp, nonce, signature string, body []byte, now time.Time) bool {
	if key == "" || timestamp == "" || nonce == "" || signature == "" {
		return false
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	diff := now.Unix() - ts
	if diff < 0 {
		diff = -diff
	}
	if diff > window {
		return false
	}
	// replay protection: a nonce is good once within the window
	set, err := g.rds.SetnxExCtx(ctx, "predix:nonce:"+nonce, "1", window)
	if err != nil || !set {
		return false
	}
	return hmac.Equal([]byte(Signature(key, method, path, timestamp, nonce, body)), []byte(signature))
}

type pathKey struct{}

// WithPath stores the request path for the logic, which cannot see the request (the signature covers the path).
func WithPath(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, pathKey{}, path)
}

// PathFrom returns the path stored by WithPath.
func PathFrom(ctx context.Context) string {
	s, _ := ctx.Value(pathKey{}).(string)
	return s
}

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg  *vendorcfg.Store
	cur  Currencies
	http call.HTTPDoer
	now  func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, http: h, now: time.Now}
}

const (
	launchGamePath       = "/agent/v1/launch_game"
	visitGamePath        = "/agent/v1/visit_game"
	issueWidgetTokenPath = "/agent/v1/issue_widget_token"
)

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username  string `json:"username"`
	GameUrl   string `json:"game_url"`
	ExpiresIn int    `json:"expires_in"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// LaunchParam is the display and deep-link part of a launch.
type LaunchParam struct {
	Currency   string
	DeviceType int
	Language   string
	BackUrl    string
	EventID    string // the event to open, optional
	OutcomeID  string // the market to open, optional
}

// WidgetTokenRsp is the Predix issue_widget_token data. BaseURL is not sent by Predix: it comes from the config.
type WidgetTokenRsp struct {
	Token     string `json:"token"`
	ExpiresIn int    `json:"expires_in"`
	BaseURL   string `json:"base_url"`
}

type launchGameReq struct {
	Account   string `json:"account,omitempty"`
	Currency  string `json:"currency,omitempty"`
	Device    string `json:"device"`
	Theme     string `json:"theme"`
	Language  string `json:"language,omitempty"`
	LobbyURL  string `json:"lobby_url,omitempty"`
	EventID   string `json:"event_id,omitempty"`
	OutcomeID string `json:"outcome_id,omitempty"`
}

type launchGameData struct {
	GameURL   string `json:"game_url"`
	ExpiresIn int    `json:"expires_in"`
}

// agentPost signs and posts to a Predix agent API path, checks the envelope code and decodes data into out. A nil body sends
// an empty one. The credentials and the signature are never logged.
func (l *Launcher) agentPost(ctx context.Context, cfg Config, path string, body any, out any) error {
	if cfg.BaseAPIURL == "" {
		return errors.New("predix: base_api_url not configured")
	}
	if cfg.ApiKey == "" || cfg.SecurityKey == "" {
		return errors.New("predix: api_key / security_key not configured")
	}
	var bodyBytes []byte
	if body != nil {
		var err error
		if bodyBytes, err = json.Marshal(body); err != nil {
			return fmt.Errorf("predix: marshal request failed: %w", err)
		}
	}
	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return err
	}
	timestamp, nonce := strconv.FormatInt(l.now().Unix(), 10), hex.EncodeToString(nb)
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.BaseAPIURL, "/")+path, bodyBytes, map[string]string{
		"x-api-key": cfg.ApiKey, "x-timestamp": timestamp, "x-nonce": nonce,
		"x-signature":  Signature(cfg.SecurityKey, http.MethodPost, path, timestamp, nonce, bodyBytes),
		"Content-Type": "application/json; charset=utf-8",
	})
	if err != nil {
		return fmt.Errorf("predix: %s request failed: %w", path, err)
	}
	var resp struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data,omitempty"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("predix: parse %s response failed: %w", path, err)
	}
	if resp.Code != 0 {
		return fmt.Errorf("predix: vendor error code=%d message=%s", resp.Code, resp.Message)
	}
	if err := json.Unmarshal(resp.Data, out); err != nil {
		return fmt.Errorf("predix: parse %s data failed: %w", path, err)
	}
	return nil
}

// WidgetToken calls issue_widget_token. The token only lets the widget SDK read events; it is not a player credential.
func (l *Launcher) WidgetToken(ctx context.Context) (WidgetTokenRsp, error) {
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return WidgetTokenRsp{}, err
	}
	var rsp WidgetTokenRsp
	if err := l.agentPost(ctx, cfg, issueWidgetTokenPath, nil, &rsp); err != nil {
		return WidgetTokenRsp{}, err
	}
	if rsp.Token == "" || rsp.ExpiresIn <= 0 {
		return WidgetTokenRsp{}, errors.New("predix: invalid widget token response")
	}
	rsp.BaseURL = strings.TrimRight(cfg.WidgetBaseURL, "/")
	return rsp, nil
}

// LaunchV1 opens a game: a member (launch_game) when userID is given, else a visitor (visit_game). With an event it deep
// links to it. userID must already be the account without the prefix; the prefix is added here.
func (l *Launcher) LaunchV1(ctx context.Context, userID string, p LaunchParam) (Rsp, error) {
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return Rsp{}, err
	}
	if cfg.BaseGameURL == "" {
		return Rsp{}, errors.New("predix: game_base_url not configured")
	}
	// internal device type (1 PC, 2+ mobile) to Predix's ("1" desktop, "2" mobile)
	device := "1"
	if p.DeviceType >= 2 {
		device = "2"
	}
	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	if strings.EqualFold(lang, "zh-CN") {
		lang = "zh-TW"
	}
	body := launchGameReq{Device: device, Theme: "dark", Language: lang, LobbyURL: p.BackUrl, EventID: p.EventID, OutcomeID: p.OutcomeID}
	path := visitGamePath
	if userID != "" {
		ccy := currency.Normalize("USD")
		if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
			if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
				return Rsp{}, fmt.Errorf("predix: %w", err)
			}
		}
		path = launchGamePath
		body.Account = cfg.Prefix + userID
		body.Currency = ccy
	}
	logx.WithContext(ctx).Infof("[login|predix|u=%s|k=%s] %s outbound request outcome=%s", userID, p.EventID, path, p.OutcomeID)
	var data launchGameData
	if err := l.agentPost(ctx, cfg, path, body, &data); err != nil {
		return Rsp{}, err
	}
	if data.GameURL == "" {
		return Rsp{}, errors.New("predix: empty game_url in response")
	}
	return Rsp{Username: userID, GameUrl: strings.TrimRight(cfg.BaseGameURL, "/") + data.GameURL, ExpiresIn: data.ExpiresIn}, nil
}

// Launch launches a member without an event deep link. param.user_id must already be in Predix account form.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	return l.LaunchV1(ctx, p.UserId, LaunchParam{Currency: p.Currency, DeviceType: p.DeviceType, Language: p.Language, BackUrl: p.BackUrl})
}
