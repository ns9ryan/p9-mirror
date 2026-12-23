// Package ezugi is the Ezugi vendor: game launch, the launch / session tokens its callbacks carry, the "rollback came before its
// debit" markers, and the hash of its callbacks. The callbacks are in internal/logic/ezugi.
package ezugi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "S9EZUGI"

// Config is t_vendor_config.settings for Ezugi (same keys as the legacy gateway).
type Config struct {
	BaseAPIURL     string `json:"base_api_url"`
	IntegratorCode int    `json:"integrator_code"` // the operator id
	SecretKey      string `json:"secret_key"`      // HMAC key of the callbacks
}

func (c *Config) Validate() error { return nil }

// HashOK checks the hash header of a callback: base64(HMAC-SHA256(secret, raw body)). An empty secret never matches.
func HashOK(got string, body []byte, secret string) bool {
	if secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal([]byte(base64.StdEncoding.EncodeToString(mac.Sum(nil))), []byte(got))
}

// ---- state: tokens, sessions, pending rollbacks ---------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

// UserInfo is what a launch token and a session token stand for (the legacy JSON).
type UserInfo struct {
	Name         string `json:"name"`
	Token        string `json:"token"`
	ID           string `json:"id"` // the user id the launch was made for
	SessionToken string `json:"session_token"`
}

// PendingRollback marks a rollback that arrived before its debit.
type PendingRollback struct {
	Amount    float64   `json:"amount"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"createdAt"`
}

const (
	// SessionTTL is how long a session token lives without a call (it is refreshed by every call).
	SessionTTL = 40 * time.Minute
	// initialTTL: the legacy launch token never expired ("temporarily no expiry"); a store with a TTL is what this one has, so it is
	// a day. Auth consumes the token anyway.
	initialTTL      = 24 * time.Hour
	pendingRollback = time.Hour
	userTTL         = 30 * 24 * time.Hour
)

// State keeps Ezugi's keys, the legacy ones, so a token issued by either gateway is honoured by both.
type State struct{ kv KV }

func NewState(kv KV) *State { return &State{kv: kv} }

func initialKey(token string) string { return "initial_token:" + token }
func sessionKey(token string) string { return "ezugi_session:" + token }
func pendingKey(account, txn string) string {
	return fmt.Sprintf("pending_rollback:%s:%s", account, txn)
}
func userKey(vendorUserID string) string { return "vendor_user:" + Code + ":" + vendorUserID }

func (s *State) put(ctx context.Context, key string, v any, ttl time.Duration) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.kv.Set(ctx, key, string(b), ttl)
}

func (s *State) find(ctx context.Context, key string, dst any) (bool, error) {
	v, ok, err := s.kv.Get(ctx, key)
	if err != nil || !ok {
		return false, err
	}
	return true, json.Unmarshal([]byte(v), dst)
}

// SaveInitial stores the launch token's player.
func (s *State) SaveInitial(ctx context.Context, u UserInfo) error {
	return s.put(ctx, initialKey(u.Token), u, initialTTL)
}

// Initial is the player of a launch token, ok false when it is unknown (or already consumed).
func (s *State) Initial(ctx context.Context, token string) (u UserInfo, ok bool, err error) {
	ok, err = s.find(ctx, initialKey(token), &u)
	return u, ok, err
}

func (s *State) RemoveInitial(ctx context.Context, token string) error {
	return s.kv.Del(ctx, initialKey(token))
}

// SaveSession stores a session token with the inactivity TTL.
func (s *State) SaveSession(ctx context.Context, u UserInfo) error {
	return s.put(ctx, sessionKey(u.SessionToken), u, SessionTTL)
}

// TouchSession reports whether the session token exists and, if so, restarts its TTL.
func (s *State) TouchSession(ctx context.Context, token string) (bool, error) {
	v, ok, err := s.kv.Get(ctx, sessionKey(token))
	if err != nil || !ok {
		return false, err
	}
	return true, s.kv.Set(ctx, sessionKey(token), v, SessionTTL)
}

// Session is the player of a session token without touching its TTL; nil when unknown or expired.
func (s *State) Session(ctx context.Context, token string) (*UserInfo, error) {
	var u UserInfo
	ok, err := s.find(ctx, sessionKey(token), &u)
	if err != nil || !ok {
		return nil, err
	}
	return &u, nil
}

// MarkPendingRollback remembers that a rollback for the transaction came before any debit.
func (s *State) MarkPendingRollback(ctx context.Context, account, txn string, amount float64) error {
	return s.put(ctx, pendingKey(account, txn), PendingRollback{Amount: amount, CreatedAt: time.Now()}, pendingRollback)
}

// PendingRollback returns nil when there is no marker.
func (s *State) PendingRollback(ctx context.Context, account, txn string) (*PendingRollback, error) {
	var p PendingRollback
	ok, err := s.find(ctx, pendingKey(account, txn), &p)
	if err != nil || !ok {
		return nil, err
	}
	return &p, nil
}

func (s *State) ClearPendingRollback(ctx context.Context, account, txn string) error {
	return s.kv.Del(ctx, pendingKey(account, txn))
}

// LoginName is the account of an Ezugi user id: the mapping saved under the legacy key, else "user<id>".
func (s *State) LoginName(ctx context.Context, userID int64) string {
	if name, ok, err := s.kv.Get(ctx, userKey(strconv.FormatInt(userID, 10))); err == nil && ok && name != "" {
		return name
	}
	return "user" + strconv.FormatInt(userID, 10)
}

// NewToken is a fresh random token (32 hex characters).
func NewToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	ValidateGame(ctx context.Context, venKey string) error
	GameInfo(ctx context.Context, venKey, parentVenCode string) (cat int64, venGameID string, err error)
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	state   *State
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, s *State) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, state: s}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
	Token    string `json:"token,omitempty"`
	Sid      string `json:"sid,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch stores a one-time launch token for the player and builds the launch link; there is no call to Ezugi. game_ven_key is
// "lobby", a game name (selectGame), or the numeric game id of the callbacks, whose ven_game_id is the table to open.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" {
		return nil, errors.New("ezugi: base_api_url not configured")
	}
	if cfg.SecretKey == "" {
		return nil, errors.New("ezugi: secret_key not configured")
	}
	token, err := NewToken()
	if err != nil {
		return nil, fmt.Errorf("ezugi: failed to generate token: %v", err)
	}
	if err := l.state.SaveInitial(ctx, UserInfo{Name: p.Username, Token: token, ID: p.UserId}); err != nil {
		logx.WithContext(ctx).Errorf("[login|ezugi|u=%s] save launch token failed: %v", p.UserId, err)
	}
	gameVenKey := p.GameVenKey
	if gameVenKey == "" {
		return nil, errors.New("ezugi: game vendor key not provided")
	}
	base := fmt.Sprintf("%s/auth/?operatorId=%v&token=%s&clientType=html5", cfg.BaseAPIURL, cfg.IntegratorCode, token)
	gameURL := base // lobby
	if _, err := strconv.Atoi(gameVenKey); err == nil {
		// a numeric ven_key is the callback gameId; Ezugi launches by tableId, which is the game row's ven_game_id
		if err := l.catalog.ValidateGame(ctx, gameVenKey); err != nil {
			return nil, fmt.Errorf("ezugi: %w", err)
		}
		_, table, err := l.catalog.GameInfo(ctx, gameVenKey, "")
		if err != nil {
			return nil, fmt.Errorf("ezugi: %w", err)
		}
		if table != "" && table != "0" && table != "lobby" {
			gameURL = base + "&openTable=" + table
		} else {
			logx.WithContext(ctx).Infof("[login|ezugi|u=%s|k=%s] game has no ven_game_id table, falling back to lobby", p.UserId, gameVenKey)
		}
	} else if gameVenKey != "lobby" {
		gameURL = base + "&selectGame=" + gameVenKey
	}
	return Rsp{Username: p.Username, GameUrl: gameURL}, nil
}
