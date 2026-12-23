// Package top10 is the TOP 10 vendor: game launch, the signature of its callbacks, and the session keys minted at launch. Its
// wallet callbacks are in internal/logic/top10.
package top10

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "TOP10"

// GiftGameKey is the placeholder game key gift and tip transactions are booked under (the doc does not scope them to a game).
// It must exist as a game row before going live.
const GiftGameKey = "top10_gift"

// Config is t_vendor_config.settings for TOP 10 (same keys as the legacy gateway).
type Config struct {
	OperatorID string `json:"operator_id"`
	CertKey    string `json:"cert_key"`
	BaseAPIURL string `json:"base_api_url"`
}

func (c *Config) Validate() error { return nil }

// SignOK checks a callback: the operator id must be ours and sign must be MD5(operatorId + certKey + time) (TOP 10 sends it in
// upper case hex). An empty cert key never matches.
func (c Config) SignOK(operatorID string, timeMs int64, sign string) bool {
	if c.CertKey == "" || operatorID != c.OperatorID {
		return false
	}
	sum := md5.Sum([]byte(fmt.Sprintf("%s%s%d", operatorID, c.CertKey, timeMs)))
	return strings.EqualFold(hex.EncodeToString(sum[:]), sign)
}

// tempGameRemap is a test-only remap the legacy gateway has: t_game has no row for pg_slot_2040102 yet, so bet and settle
// callbacks for it fail the game check; they are booked under the registered pg_slot_1 instead. Remove it once the game is
// registered.
var tempGameRemap = map[string]string{
	"pg_slot_2040102": "pg_slot_1",
}

// MapGameID applies tempGameRemap.
func MapGameID(gameID string) string {
	if mapped, ok := tempGameRemap[gameID]; ok {
		return mapped
	}
	return gameID
}

// ---- session keys ---------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

const sessionTTL = 24 * time.Hour

// Sessions keeps one marker per (player, session key), under the legacy key: each launch mints its own key, so a player on
// several devices holds several valid keys and a later launch never evicts an earlier one.
type Sessions struct{ kv KV }

func NewSessions(kv KV) *Sessions { return &Sessions{kv: kv} }

func sessionKey(player, key string) string { return "top10:session:" + player + ":" + key }

func (s *Sessions) Save(ctx context.Context, player, key string) error {
	return s.kv.Set(ctx, sessionKey(player, key), "1", sessionTTL)
}

// Valid reports whether key was minted for the player and has not expired. An empty key is let through, and so is a lookup that
// fails: only a key that actively fails to match any known launch is refused.
func (s *Sessions) Valid(ctx context.Context, player, key string) bool {
	if key == "" {
		return true
	}
	_, ok, err := s.kv.Get(ctx, sessionKey(player, key))
	if err != nil {
		return true
	}
	return ok
}

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg      *vendorcfg.Store
	cur      Currencies
	sessions *Sessions
	http     call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, s *Sessions, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, sessions: s, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// operatorToken is POST /api/token (5.1). It is fetched on every launch, not cached (the doc recommends a refresh about every 50
// minutes); cache it if the launch volume makes the extra round trip matter.
func (l *Launcher) operatorToken(ctx context.Context, cfg Config) (string, error) {
	body, _ := json.Marshal(map[string]string{"operatorId": cfg.OperatorID, "certKey": cfg.CertKey})
	apiURL := strings.TrimRight(cfg.BaseAPIURL, "/") + "/api/token"
	_, raw, err := call.PostJSON(ctx, l.http, apiURL, body, nil)
	if err != nil {
		return "", fmt.Errorf("top10: token request failed: %w", err)
	}
	var resp struct {
		Token  string   `json:"token"`
		Code   int      `json:"code"`
		Errors []string `json:"errors,omitempty"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("top10: parse token response failed: %v, body: %s", err, raw)
	}
	if resp.Token == "" {
		return "", fmt.Errorf("top10: token error code=%d errors=%v", resp.Code, resp.Errors)
	}
	return resp.Token, nil
}

// Launch calls POST /api/game/launch (5.2) and returns the game url. game_ven_key is TOP 10's game id.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" || cfg.OperatorID == "" || cfg.CertKey == "" {
		return nil, errors.New("top10: operator_id / cert_key / base_api_url not configured")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("top10: game_ven_key is required")
	}
	token, err := l.operatorToken(ctx, cfg)
	if err != nil {
		return nil, err
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("top10: %w", err)
		}
	}
	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return nil, err
	}
	sessionKey := hex.EncodeToString(nb)
	// always H5 (1) at the vendor's request; the device type is ignored until PC is needed
	body, err := json.Marshal(map[string]any{
		"token": token, "playerId": p.UserId, "currencyId": ccy, "language": lang, "gameId": p.GameVenKey, "playerSessionKey": sessionKey, "platform": 1,
	})
	if err != nil {
		return nil, fmt.Errorf("top10: marshal launch request failed: %w", err)
	}
	apiURL := strings.TrimRight(cfg.BaseAPIURL, "/") + "/api/game/launch"
	logx.WithContext(ctx).Infof("[login|top10|u=%s] launch request %s", p.UserId, apiURL)
	_, raw, err := call.PostJSON(ctx, l.http, apiURL, body, nil)
	if err != nil {
		return nil, fmt.Errorf("top10: launch request failed: %w", err)
	}
	var resp struct {
		GameUrl string   `json:"gameUrl"`
		Code    int      `json:"code"`
		Errors  []string `json:"errors,omitempty"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		logx.WithContext(ctx).Errorf("[login|top10|u=%s] unmarshal launch response failed: %v, body: %s", p.UserId, err, raw)
		return nil, fmt.Errorf("top10: parse response failed: %w", err)
	}
	if resp.GameUrl == "" {
		return nil, fmt.Errorf("top10: launch error code=%d errors=%v", resp.Code, resp.Errors)
	}
	if err := l.sessions.Save(ctx, p.UserId, sessionKey); err != nil {
		logx.WithContext(ctx).Errorf("[login|top10|u=%s] cache playerSessionKey failed: %v", p.UserId, err)
	}
	return Rsp{Username: p.UserId, GameUrl: resp.GameUrl}, nil
}
