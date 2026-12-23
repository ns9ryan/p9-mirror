// Package softswiss is the SoftSwiss vendor (casino game aggregator): game launch, request signing and the
// small pieces of state its wallet callbacks need. The callbacks themselves are in internal/logic/softswiss.
//
// Both directions are signed the same way: X-REQUEST-SIGN is the lowercase hex HMAC-SHA256 of the raw JSON
// body, keyed with the vendor's secret_key.
package softswiss

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"
)

// Code is the vendor code (t_vendor_config.code and the login ven_code).
const Code = "SOFTSWISS"

// SignHeader carries the signature, in requests to us and in our requests to SoftSwiss.
const SignHeader = "X-REQUEST-SIGN"

// Config is t_vendor_config.settings for SoftSwiss (same keys as the legacy gateway).
type Config struct {
	BaseAPIURL         string `json:"base_api_url"`
	SecretKey          string `json:"secret_key"`
	CasinoID           string `json:"casino_id"`
	LaunchURLPath      string `json:"launch_url_path"`
	IssueBonusURL      string `json:"issue_bonus_url"`
	IssueFreeSpinsURL  string `json:"issue_free_spins_url"`
	IssueFreeChipsURL  string `json:"issue_free_chips_url"`
	CancelBonusURL     string `json:"cancel_bonus_url"`
	CancelFreeSpinsURL string `json:"cancel_free_spins_url"`
	CancelFreeChipsURL string `json:"cancel_free_chips_url"`
}

// Validate only insists on the secret: every callback needs it, while the URLs are checked by the one
// operation that uses them (launch, issue, cancel).
func (c *Config) Validate() error {
	if c.SecretKey == "" {
		return errors.New("secret_key is required")
	}
	return nil
}

func LoadConfig(ctx context.Context, s *vendorcfg.Store) (Config, error) {
	return vendorcfg.Load[Config](ctx, s, Code)
}

// Sign is the hex HMAC-SHA256 of body.
func Sign(body, key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// Verify checks a received signature (case-insensitive hex) against the body in constant time.
func Verify(body []byte, key, received string) bool {
	return hmac.Equal([]byte(Sign(body, []byte(key))), []byte(strings.ToLower(received)))
}

// Profile is what SoftSwiss wants to know about the player at launch.
type Profile struct {
	Email       string
	Realname    string
	Nickname    string
	BirthdateMs int64
	CreatedMs   int64
	Currency    string
}

// Profiles reads a player's profile. It returns (nil, nil) when there is no such player.
type Profiles interface {
	Profile(ctx context.Context, userID string) (*Profile, error)
}

type Launcher struct {
	cfg      *vendorcfg.Store
	profiles Profiles
	http     call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, p Profiles, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, profiles: p, http: h}
}

type launchReq struct {
	CasinoID       string       `json:"casino_id"`
	Game           string       `json:"game"`
	Locale         string       `json:"locale"`
	IP             string       `json:"ip"`
	ClientType     string       `json:"client_type"`
	URLs           launchURLs   `json:"urls"`
	Player         launchPlayer `json:"player"`
	Jurisdiction   string       `json:"jurisdiction"`
	SessionPayload string       `json:"session_payload"`
}

type launchURLs struct {
	ReturnURL  string `json:"return_url,omitempty"`
	DepositURL string `json:"deposit_url,omitempty"`
}

type launchPlayer struct {
	ID           string   `json:"id"`
	Email        string   `json:"email,omitempty"`
	Firstname    string   `json:"firstname"`
	Lastname     string   `json:"lastname"`
	Nickname     string   `json:"nickname"`
	DateOfBirth  string   `json:"date_of_birth"`
	RegisteredAt string   `json:"registered_at"`
	Country      string   `json:"country"`
	Tags         []string `json:"tags"`
	Currency     string   `json:"currency"`
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	LaunchUrl string `json:"launch_url"`
}

func (r Rsp) GameURL() string     { return r.LaunchUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch implements launch.Launcher.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := LoadConfig(ctx, l.cfg)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" {
		return nil, errors.New("softswiss: base_api_url not configured")
	}
	if cfg.LaunchURLPath == "" {
		return nil, errors.New("softswiss: launch_url_path not configured")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("softswiss: game vendor key not provided")
	}
	prof, err := l.profiles.Profile(ctx, p.UserId)
	if err != nil {
		return nil, fmt.Errorf("softswiss: get user info failed: %w", err)
	}
	if prof == nil {
		return nil, errors.New("softswiss: user not found")
	}
	name := prof.Realname
	if name == "" {
		name = prof.Nickname
	}

	// SoftSwiss rejects non-public IPs (loopback, docker/private ranges) with "Player is invalid" (api_code 101).
	// ponytail: legacy swaps them for 8.8.8.8, a dev-only fallback that also applies in production.
	ip := p.Ip
	if a := net.ParseIP(ip); a == nil || !a.IsGlobalUnicast() || a.IsPrivate() {
		ip = "8.8.8.8"
	}
	locale := "en"
	if len(p.Language) >= 2 {
		locale = strings.ToLower(p.Language[:2])
	}
	depositURL := ""
	if u, err := url.Parse(p.BackUrl); err == nil && u.Host != "" {
		depositURL = u.Scheme + "://" + u.Host + "/personal/recharge"
	}

	body, err := json.Marshal(launchReq{
		CasinoID: cfg.CasinoID,
		Game:     p.GameVenKey,
		Locale:   locale,
		IP:       ip,
		// ponytail: legacy sends "mobile" for every device type (both branches of its device check say so).
		ClientType: "mobile",
		// ponytail: the next three are hard-coded in the legacy launch (jurisdiction, session payload, country).
		Jurisdiction:   "DE",
		SessionPayload: "string",
		URLs:           launchURLs{ReturnURL: p.BackUrl, DepositURL: depositURL},
		Player: launchPlayer{
			ID: p.UserId, Email: prof.Email, Firstname: name, Lastname: name, Nickname: prof.Nickname,
			DateOfBirth:  time.UnixMilli(prof.BirthdateMs).UTC().Format(time.RFC3339),
			RegisteredAt: time.UnixMilli(prof.CreatedMs).UTC().Format(time.RFC3339),
			Country:      "DE", Tags: []string{"vip"}, Currency: prof.Currency,
		},
	})
	if err != nil {
		return nil, err
	}

	// Without the Content-Type SoftSwiss answers 400 api_code 404 "Not found." (call.PostJSON sets it).
	apiURL := strings.TrimRight(cfg.BaseAPIURL, "/") + "/" + strings.TrimLeft(cfg.LaunchURLPath, "/")
	status, raw, err := call.PostJSON(ctx, l.http, apiURL, body, map[string]string{SignHeader: Sign(body, []byte(cfg.SecretKey))})
	if err != nil {
		return nil, fmt.Errorf("softswiss: launch request failed: %w", err)
	}
	var res Rsp
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("softswiss: parse response (status %d): %w", status, err)
	}
	if res.LaunchUrl == "" {
		return nil, fmt.Errorf("softswiss: empty launch_url in response (status %d)", status)
	}
	return res, nil
}
