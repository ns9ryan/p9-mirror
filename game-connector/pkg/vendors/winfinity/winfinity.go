// Package winfinity is the Winfinity vendor: game launch, the RS256 token every callback arrives in, and the Redis state its
// callbacks read (the master sessions, and the bets of a table still waiting for the round to finish). Its wallet callback is
// in internal/logic/winfinity.
package winfinity

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/golang-jwt/jwt/v5"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

const Code = "WINFINITY"

// PublicKeyName is the etcd pem/ name of the key the callbacks are verified with.
const PublicKeyName = "winfinity_public"

const keyCacheTTL = 5 * time.Minute

// Config is t_vendor_config.settings for Winfinity (same keys as the legacy gateway).
type Config struct {
	BaseAPIURL    string `json:"base_api_url"`
	SecretKey     string `json:"secret_key"`
	ClientID      string `json:"client_id"`
	LaunchUrlPath string `json:"launch_url_path"`
	TokenPath     string `json:"token_path"`
}

func (c *Config) Validate() error { return nil }

// ---- token ----------------------------------------------------------------------------------------

// Keys reads Winfinity's PEM public key through fetch (etcd in production) and keeps it for a few minutes.
type Keys struct {
	fetch func(ctx context.Context, name string) (string, error)
	now   func() time.Time

	mu  sync.Mutex
	pub *rsa.PublicKey
	at  time.Time
}

func NewKeys(fetch func(ctx context.Context, name string) (string, error)) *Keys {
	return &Keys{fetch: fetch, now: time.Now}
}

func (k *Keys) publicKey(ctx context.Context) (*rsa.PublicKey, error) {
	k.mu.Lock()
	pub, at := k.pub, k.at
	k.mu.Unlock()
	if pub != nil && k.now().Sub(at) <= keyCacheTTL {
		return pub, nil
	}
	s, err := k.fetch(ctx, PublicKeyName)
	if err != nil {
		return nil, err
	}
	b, _ := pem.Decode([]byte(s))
	if b == nil {
		return nil, errors.New("failed to parse PEM block containing public key")
	}
	parsed, err := x509.ParsePKIXPublicKey(b.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse public key: %w", err)
	}
	pub, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("not an RSA public key")
	}
	k.mu.Lock()
	k.pub, k.at = pub, k.now()
	k.mu.Unlock()
	return pub, nil
}

// Claims verifies a callback's RS256 token and returns its claims as JSON: the "payload" claim when there is one, else the
// claims themselves.
func (k *Keys) Claims(ctx context.Context, token string) ([]byte, error) {
	pub, err := k.publicKey(ctx)
	if err != nil {
		return nil, err
	}
	parsed, err := jwt.Parse(token, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok || t.Method.Alg() != "RS256" {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return pub, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok || !parsed.Valid {
		return nil, errors.New("invalid token")
	}
	if nested, ok := claims["payload"].(map[string]any); ok {
		return json.Marshal(nested)
	}
	return json.Marshal(claims)
}

// ---- state ----------------------------------------------------------------------------------------

const sessionTTLSeconds = 24 * 60 * 60 // the spec recommends a token life of 24h or more

// Session is the player a master session id stands for.
type Session struct {
	PlayerID string `json:"player_id"`
	Currency string `json:"currency"`
}

// State keeps the master sessions and the open bets of each table under the legacy keys, so a state written by either gateway
// is honoured by both.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

func sessionKey(msid string) string { return "wallet:wallet:winfinity:session:" + msid }

// pendingKey is the set of a table's bets that no payout has settled yet.
func pendingKey(msid, tbid string) string { return "winfinity:pending:data:" + msid + ":" + tbid }

func (s *State) SaveSession(ctx context.Context, msid string, sess Session) error {
	if msid == "" {
		return errors.New("master session id is required")
	}
	b, _ := json.Marshal(sess)
	return s.rds.SetexCtx(ctx, sessionKey(msid), string(b), sessionTTLSeconds)
}

// Session returns false when the master session is unknown or expired.
func (s *State) Session(ctx context.Context, msid string) (*Session, bool) {
	v, err := s.rds.GetCtx(ctx, sessionKey(msid))
	if err != nil || v == "" {
		return nil, false
	}
	var sess Session
	if json.Unmarshal([]byte(v), &sess) != nil {
		return nil, false
	}
	return &sess, true
}

func (s *State) EndSession(ctx context.Context, msid string) error {
	_, err := s.rds.DelCtx(ctx, sessionKey(msid))
	return err
}

// AddPending records a bet of the table as open.
func (s *State) AddPending(ctx context.Context, msid, tbid, betNo string) error {
	if betNo == "" {
		return errors.New("betNo is required")
	}
	_, err := s.rds.SaddCtx(ctx, pendingKey(msid, tbid), betNo)
	return err
}

func (s *State) RemovePending(ctx context.Context, msid, tbid, betNo string) error {
	_, err := s.rds.SremCtx(ctx, pendingKey(msid, tbid), betNo)
	return err
}

// Pending is the open bets of the table.
func (s *State) Pending(ctx context.Context, msid, tbid string) ([]string, error) {
	return s.rds.SmembersCtx(ctx, pendingKey(msid, tbid))
}

// LoginName is the local account of a Winfinity player id: the mapping saved at launch when there is one, else "user<id>" for
// a numeric id, else the id itself.
func (s *State) LoginName(ctx context.Context, playerID string) string {
	if name, err := s.rds.GetCtx(ctx, "vendor_user:"+Code+":"+playerID); err == nil && name != "" {
		return name
	}
	if id, err := strconv.ParseInt(playerID, 10, 64); err == nil {
		return "user" + strconv.FormatInt(id, 10)
	}
	return playerID
}

// ---- launch ---------------------------------------------------------------------------------------

type Launcher struct {
	cfg   *vendorcfg.Store
	state *State
	http  call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, s *State, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, state: s, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	LaunchUrl       string `json:"launch_url"`
	MasterSessionID string `json:"masterSessionId"`
}

func (r Rsp) GameURL() string     { return r.LaunchUrl }
func (r Rsp) AccessToken() string { return "" }

type tokenReq struct {
	GrantType    string   `json:"grant_type"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	Scope        []string `json:"scope"`
}

type masterSessionUser struct {
	PartnerSiteID string `json:"partnerSiteId"`
	UserID        string `json:"userId"`
	Language      string `json:"language"`
}

type masterSessionReq struct {
	User      masterSessionUser `json:"user"`
	Currency  string            `json:"currency"`
	Country   string            `json:"country"`
	Device    string            `json:"device"`
	IPAddress string            `json:"ipAddress"`
	TableID   string            `json:"tableId,omitempty"`
}

type masterSessionResp struct {
	Data struct {
		FrameURL        string `json:"frameUrl"`
		MasterSessionID string `json:"masterSessionId"`
	} `json:"data"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Launch gets an access token, starts a master session for the player on the table (game_ven_key; the lobby when the table is
// unavailable) and saves the session. Winfinity then calls back with the master session id.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	switch {
	case cfg.BaseAPIURL == "":
		return nil, errors.New("winfinity: base_api_url not configured")
	case cfg.SecretKey == "":
		return nil, errors.New("winfinity: secret_key not configured")
	case cfg.ClientID == "":
		return nil, errors.New("winfinity: client_id not configured")
	case cfg.LaunchUrlPath == "":
		return nil, errors.New("winfinity: launch_url_path not configured")
	case cfg.TokenPath == "":
		return nil, errors.New("winfinity: token_path not configured")
	}
	base := strings.TrimRight(cfg.BaseAPIURL, "/")

	body, _ := json.Marshal(tokenReq{GrantType: "client_credentials", ClientID: cfg.ClientID, ClientSecret: cfg.SecretKey, Scope: []string{"partner_client.call"}})
	_, raw, err := call.PostJSON(ctx, l.http, base+"/"+strings.TrimLeft(cfg.TokenPath, "/"), body, map[string]string{"Accept": "application/json"})
	if err != nil {
		return nil, fmt.Errorf("winfinity: token request failed: %w", err)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil {
		logx.WithContext(ctx).Errorf("[token|winfinity] unmarshal token response failed: %v", err)
		return nil, fmt.Errorf("winfinity: parse response failed: %w", err)
	}
	if tok.AccessToken == "" {
		return nil, errors.New("winfinity: empty token in response")
	}

	parts := strings.Split(p.Language, "-")
	// "en" has no region part; fall back to US (map language to country properly if Winfinity validates it)
	country := "US"
	if len(parts) > 1 {
		country = parts[1]
	}
	ms := masterSessionReq{
		User:     masterSessionUser{PartnerSiteID: cfg.ClientID, UserID: p.UserId, Language: parts[0]},
		Currency: p.Currency, Country: country, Device: "mobile", IPAddress: p.Ip, TableID: p.GameVenKey,
	}
	url := base + "/" + strings.TrimLeft(cfg.LaunchUrlPath, "/")
	var resp masterSessionResp
	// the second pass drops the table, so a table that is not available falls back to the lobby
	for attempt := 0; attempt < 2; attempt++ {
		b, _ := json.Marshal(ms)
		_, raw, err := call.PostJSON(ctx, l.http, url, b, map[string]string{"Accept": "application/json", "Authorization": "Bearer " + tok.AccessToken})
		if err != nil {
			return nil, err
		}
		resp = masterSessionResp{}
		if err := json.Unmarshal(raw, &resp); err != nil {
			logx.WithContext(ctx).Errorf("[login|winfinity|u=%s] unmarshal master session response failed: %v", p.UserId, err)
			return nil, fmt.Errorf("winfinity: parse response failed: %w", err)
		}
		if resp.Data.FrameURL != "" || ms.TableID == "" {
			break
		}
		logx.WithContext(ctx).Infof("[login|winfinity|u=%s|k=%s] table unavailable, falling back to lobby resp=%s", p.UserId, ms.TableID, raw)
		ms.TableID = ""
	}
	if resp.Data.FrameURL == "" {
		if resp.Error != nil {
			return nil, fmt.Errorf("winfinity: %d %s", resp.Error.Code, resp.Error.Message)
		}
		return nil, errors.New("winfinity: empty launch url")
	}
	if resp.Data.MasterSessionID == "" {
		return nil, errors.New("winfinity: empty master session id")
	}
	if err := l.state.SaveSession(ctx, resp.Data.MasterSessionID, Session{PlayerID: p.UserId, Currency: p.Currency}); err != nil {
		logx.WithContext(ctx).Errorf("[login|winfinity|u=%s] save session failed: %v", p.UserId, err)
	}
	return Rsp{LaunchUrl: resp.Data.FrameURL, MasterSessionID: resp.Data.MasterSessionID}, nil
}
