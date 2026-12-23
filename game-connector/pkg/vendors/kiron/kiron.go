// Package kiron is the Kiron (QT Platform) vendor: game launch, the wallet sessions its callbacks check, the OAuth token of
// its API, and the markers of rollbacks that came before their bet. Its wallet callbacks are in internal/logic/kiron.
package kiron

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

// Code is the vendor code Kiron is registered under (t_vendor_config and the wallet service).
const Code = "RT775KIRON"

// RewardGameKey is the t_game.ven_key rewards (they carry no gameId) are booked under.
const RewardGameKey = "KIRON_REWARD"

const (
	defaultLang    = "en_US"
	defaultCountry = "CN" // QT requires a country and none reaches here per player
	sessionTTL     = 24 * time.Hour
	rollbackTTL    = time.Hour // how long a rollback that beat its bet blocks that bet
)

// Config is t_vendor_config.settings for Kiron (same keys as the legacy gateway). PassKey authenticates the wallet callbacks
// (Pass-Key header); Username and Password fetch the OAuth token of the launch API.
type Config struct {
	BaseAPIURL string `json:"base_api_url"` // e.g. https://api-int.qtplatform.com
	Username   string `json:"username"`
	Password   string `json:"password"`
	PassKey    string `json:"pass_key"`
}

func (c *Config) Validate() error { return nil }

// PassKeyOK checks the Pass-Key header (a "Bearer " prefix is tolerated: the rewards sample shows one). An empty key never
// matches.
func (c Config) PassKeyOK(header string) bool {
	got := strings.TrimPrefix(header, "Bearer ")
	return c.PassKey != "" && subtle.ConstantTimeCompare([]byte(got), []byte(c.PassKey)) == 1
}

// ---- state ----------------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

// Session is what a walletSessionId stands for. QT echoes it in the Wallet-Session header; verify session and withdrawal
// require it, the other calls do not.
type Session struct {
	PlayerID string `json:"player_id"`
	Currency string `json:"currency"`
}

// PendingRollback marks a rollback that arrived before its bet.
type PendingRollback struct {
	Amount    float64   `json:"amount"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"createdAt"`
}

// State keeps the sessions, the OAuth token and the rollback markers under the legacy keys, so a state written by either
// gateway is honoured by both.
type State struct{ kv KV }

func NewState(kv KV) *State { return &State{kv: kv} }

const accessTokenKey = "kiron:access_token"

func sessionKey(id string) string         { return "kiron:session:" + id }
func rollbackKey(user, bet string) string { return "pending_rollback:" + user + ":" + bet }

func (s *State) SaveSession(ctx context.Context, id string, sess Session) error {
	if id == "" {
		return errors.New("session id is required")
	}
	b, _ := json.Marshal(sess)
	return s.kv.Set(ctx, sessionKey(id), string(b), sessionTTL)
}

// Session returns nil when the session is missing or expired.
func (s *State) Session(ctx context.Context, id string) *Session {
	if id == "" {
		return nil
	}
	v, ok, err := s.kv.Get(ctx, sessionKey(id))
	if err != nil || !ok {
		return nil
	}
	var sess Session
	if json.Unmarshal([]byte(v), &sess) != nil {
		return nil
	}
	return &sess
}

// MarkRollback records that bet was rolled back before it arrived.
func (s *State) MarkRollback(ctx context.Context, user, bet string, amount float64) error {
	b, _ := json.Marshal(PendingRollback{Amount: amount, CreatedAt: time.Now()})
	return s.kv.Set(ctx, rollbackKey(user, bet), string(b), rollbackTTL)
}

// Rollback returns the marker of a bet rolled back before it arrived, or nil.
func (s *State) Rollback(ctx context.Context, user, bet string) *PendingRollback {
	v, ok, err := s.kv.Get(ctx, rollbackKey(user, bet))
	if err != nil || !ok {
		return nil
	}
	var p PendingRollback
	if json.Unmarshal([]byte(v), &p) != nil {
		return nil
	}
	return &p
}

func (s *State) ClearRollback(ctx context.Context, user, bet string) error {
	return s.kv.Del(ctx, rollbackKey(user, bet))
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
}

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	cur     Currencies
	state   *State
	http    call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, s *State, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, state: s, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type launchReq struct {
	PlayerID        string `json:"playerId"`
	Currency        string `json:"currency"`
	Country         string `json:"country"`
	Lang            string `json:"lang"`
	Mode            string `json:"mode"`
	Device          string `json:"device"`
	ReturnURL       string `json:"returnUrl"`
	WalletSessionID string `json:"walletSessionId"`
	IPAddress       string `json:"ipAddress,omitempty"`
}

// accessToken returns the cached QT OAuth token, fetching one when it is missing or force is set (QT: reuse the token and ask
// for a new one only after a 401).
func (l *Launcher) accessToken(ctx context.Context, cfg Config, base string, force bool) (string, error) {
	return accessToken(ctx, l.state, l.http, cfg, base, force)
}

// accessToken is the shared body: the launcher and the sweeper both talk to QT with this token.
func accessToken(ctx context.Context, state *State, h call.HTTPDoer, cfg Config, base string, force bool) (string, error) {
	if !force {
		if v, ok, err := state.kv.Get(ctx, accessTokenKey); err == nil && ok && v != "" {
			return v, nil
		}
	}
	q := url.Values{"grant_type": {"password"}, "response_type": {"token"}, "username": {cfg.Username}, "password": {cfg.Password}}
	status, raw, err := call.Do(ctx, h, http.MethodPost, base+"/v1/auth/token?"+q.Encode(), nil, map[string]string{"Accept": "application/json"})
	if err != nil {
		return "", fmt.Errorf("auth token request: %w", err)
	}
	var rsp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"` // milliseconds
		Code        string `json:"code"`
		Message     string `json:"message"`
	}
	if err := json.Unmarshal(raw, &rsp); err != nil || status != http.StatusOK || rsp.AccessToken == "" {
		return "", fmt.Errorf("auth token status=%d code=%s msg=%s", status, rsp.Code, rsp.Message)
	}
	ttl := time.Duration(rsp.ExpiresIn)*time.Millisecond - 10*time.Minute // keep well inside the idle timeout
	if ttl < time.Minute {
		ttl = time.Hour
	}
	if err := state.kv.Set(ctx, accessTokenKey, rsp.AccessToken, ttl); err != nil {
		logx.WithContext(ctx).Errorf("[login|kiron] cache access token failed: %v", err)
	}
	return rsp.AccessToken, nil
}

// Launch calls QT's POST /v1/games/{gameId}/launch-url; game_ven_key is the QT game id (for example TK-froggrog).
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" || cfg.Username == "" || cfg.Password == "" {
		return nil, errors.New("kiron: base_api_url / username / password not configured")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("kiron: game_ven_key (QT gameId) is required")
	}
	base := strings.TrimRight(cfg.BaseAPIURL, "/")
	account := p.Username
	if account == "" {
		account = "user" + p.UserId
	}
	// the vendor currency is the first of the vendor settings' currency; USD only when that is unset
	vc := l.cur.VendorCurrencies(ctx, Code)
	primary := "USD"
	if len(vc) > 0 {
		primary = vc[0]
	}
	ccy := currency.Normalize(primary)
	if len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("kiron: %w", err)
		}
	}
	device := "desktop"
	if p.DeviceType >= 2 {
		device = "mobile"
	}
	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return nil, err
	}
	sessionID := hex.EncodeToString(nb)
	if err := l.state.SaveSession(ctx, sessionID, Session{PlayerID: account, Currency: ccy}); err != nil {
		return nil, fmt.Errorf("kiron: save session failed: %w", err)
	}
	body, err := json.Marshal(launchReq{
		PlayerID: account, Currency: ccy, Country: defaultCountry, Lang: strings.ReplaceAll(l.catalog.Lang(ctx, Code, p.Language, defaultLang), "-", "_"),
		Mode: "real", Device: device, ReturnURL: p.BackUrl, WalletSessionID: sessionID, IPAddress: p.Ip,
	})
	if err != nil {
		return nil, fmt.Errorf("kiron: marshal request: %w", err)
	}
	launchURL := base + "/v1/games/" + url.PathEscape(p.GameVenKey) + "/launch-url"
	for attempt := 0; ; attempt++ {
		token, err := l.accessToken(ctx, cfg, base, attempt > 0)
		if err != nil {
			return nil, fmt.Errorf("kiron: %w", err)
		}
		status, raw, err := call.PostJSON(ctx, l.http, launchURL, body, map[string]string{"Authorization": "Bearer " + token})
		logx.WithContext(ctx).Infof("[login|kiron|u=%s|k=%s] launch-url response status=%d err=%v body=%s", account, sessionID, status, err, raw)
		if err != nil {
			return nil, fmt.Errorf("kiron: launch-url request failed: %w", err)
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			_ = l.state.kv.Del(ctx, accessTokenKey) // an expired token: fetch a new one and try once more
			continue
		}
		var rsp struct {
			URL     string `json:"url"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(raw, &rsp); err != nil {
			return nil, fmt.Errorf("kiron: parse response (status %d): %w", status, err)
		}
		if status != http.StatusOK || rsp.URL == "" {
			return nil, fmt.Errorf("kiron: launch-url status=%d code=%s msg=%s", status, rsp.Code, rsp.Message)
		}
		return Rsp{Username: account, GameUrl: rsp.URL}, nil
	}
}
