// Package bng is the BNG (Booongo, wallet code s9BNG) vendor: game launch, the Security-Hash of its calls, and the
// state its seamless wallet needs between calls. Its callbacks are in internal/logic/bng.
package bng

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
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

// Code is the vendor code of t_vendor_config and of the wallet.
const Code = "s9BNG"

// Config is t_vendor_config.settings for BNG (same keys as the legacy gateway).
type Config struct {
	GameServerURL     string   `json:"game_server_url"`     // the game runner's base url
	PlatformServerURL string   `json:"platform_server_url"` // the operator API's base url
	ProjectName       string   `json:"project_name"`
	Wl                string   `json:"wl"`
	WalletSignKey     string   `json:"wallet_sign_key"` // empty: no Security-Hash
	APIToken          string   `json:"api_token"`
	OperatorSignKey   string   `json:"operator_sign_key"`
	DefaultLang       string   `json:"default_lang"`
	AllowedIPs        []string `json:"allowed_ips"` // empty: every caller
}

// IPAllowed reports whether a caller may use the wallet endpoint.
func (c Config) IPAllowed(ip string) bool {
	return len(c.AllowedIPs) == 0 || slices.Contains(c.AllowedIPs, ip)
}

// Hash is the Security-Hash of a body: hex HMAC-SHA256 keyed with wallet_sign_key.
func (c Config) Hash(body []byte) string {
	m := hmac.New(sha256.New, []byte(c.WalletSignKey))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// HashOK checks a call's Security-Hash; it passes when no key is configured.
func (c Config) HashOK(body []byte, got string) bool {
	return c.WalletSignKey == "" || (got != "" && subtle.ConstantTimeCompare([]byte(c.Hash(body)), []byte(got)) == 1)
}

// ---- state ----------------------------------------------------------------------------------------

// Session is what a launch remembers for the login command that carries its token.
type Session struct {
	PlayerID string `json:"player_id"`
	Currency string `json:"currency"`
	Brand    string `json:"brand"`
	Mode     string `json:"mode"`
	GameID   string `json:"game_id"`
}

// Round is what the wallet has done for one game round, so a later command knows where it stands.
type Round struct {
	Anchor  bool                  `json:"anchor"`  // the wallet order of the round exists
	Bet     float64               `json:"bet"`     // the stake taken so far
	Win     float64               `json:"win"`     // the payout credited so far
	Settled bool                  `json:"settled"` // the order was settled once
	Txns    map[string][2]float64 `json:"txns"`    // uid -> [bet, win] that command applied
}

const (
	tokenTTL  = 26 * time.Hour
	replayTTL = 24 * time.Hour
	roundTTL  = 72 * time.Hour
)

// State keeps the launch sessions, the balance versions, the answers sent and the rounds, under the legacy keys (which
// do carry "wallet:" twice).
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

func tokenKey(t string) string    { return "wallet:wallet:bng:token:" + t }
func verKey(p, c string) string   { return "wallet:wallet:bng:ver:" + p + ":" + c }
func replayKey(uid string) string { return "wallet:wallet:bng:uid:" + uid }
func roundKey(p, r string) string { return "wallet:wallet:bng:round:" + p + ":" + r }

func (s *State) SaveSession(ctx context.Context, token string, sess Session) error {
	b, _ := json.Marshal(sess)
	return s.rds.SetexCtx(ctx, tokenKey(token), string(b), int(tokenTTL.Seconds()))
}

func (s *State) Session(ctx context.Context, token string) (*Session, bool) {
	v, err := s.rds.GetCtx(ctx, tokenKey(token))
	if err != nil || v == "" {
		return nil, false
	}
	var sess Session
	if json.Unmarshal([]byte(v), &sess) != nil {
		return nil, false
	}
	return &sess, true
}

// BumpVersion counts a balance change; ReadVersion is the count (BNG wants it with every balance).
func (s *State) BumpVersion(ctx context.Context, player, ccy string) int64 {
	n, err := s.rds.IncrCtx(ctx, verKey(player, ccy))
	if err != nil {
		return 0
	}
	return n
}

func (s *State) ReadVersion(ctx context.Context, player, ccy string) int64 {
	v, _ := s.rds.GetCtx(ctx, verKey(player, ccy))
	n, _ := strconv.ParseInt(v, 10, 64)
	return n
}

func (s *State) SaveReplay(ctx context.Context, uid string, body []byte) {
	_ = s.rds.SetexCtx(ctx, replayKey(uid), string(body), int(replayTTL.Seconds()))
}

func (s *State) Replay(ctx context.Context, uid string) ([]byte, bool) {
	v, err := s.rds.GetCtx(ctx, replayKey(uid))
	if err != nil || v == "" {
		return nil, false
	}
	return []byte(v), true
}

func (s *State) Round(ctx context.Context, player, round string) *Round {
	r := &Round{Txns: map[string][2]float64{}}
	if v, err := s.rds.GetCtx(ctx, roundKey(player, round)); err == nil && v != "" {
		if json.Unmarshal([]byte(v), r) != nil {
			r = &Round{}
		}
	}
	if r.Txns == nil {
		r.Txns = map[string][2]float64{}
	}
	return r
}

func (s *State) SaveRound(ctx context.Context, player, round string, r *Round) {
	b, _ := json.Marshal(r)
	_ = s.rds.SetexCtx(ctx, roundKey(player, round), string(b), int(roundTTL.Seconds()))
}

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg   *vendorcfg.Store
	cur   Currencies
	state *State
	http  call.HTTPDoer
	now   func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, s *State, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, state: s, http: h, now: time.Now}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch stores a session for the player and asks the game runner for the game url; BNG calls back with the token.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	base := cfg.GameServerURL
	if base == "" {
		base = cfg.PlatformServerURL // for environments not yet split into two urls
	}
	if base == "" || cfg.ProjectName == "" {
		return nil, errors.New("bng: game_server_url/project_name not configured")
	}
	username := p.Username
	if username == "" {
		id, _ := strconv.ParseInt(p.UserId, 10, 64)
		username = "user" + strconv.FormatInt(id, 10)
	}
	gameID := strings.TrimSpace(p.GameVenKey)
	if gameID == "" {
		return nil, errors.New("bng: game_ven_key (numeric game id) is required")
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("bng: %w", err)
		}
	}
	lang := p.Language
	if lang == "" {
		lang = cfg.DefaultLang
	}
	if lang == "" {
		lang = "en"
	}
	platform := "desktop"
	if p.DeviceType >= 2 {
		platform = "mobile"
	}
	tb := make([]byte, 16)
	if _, err := rand.Read(tb); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tb)
	if err := l.state.SaveSession(ctx, token, Session{PlayerID: username, Currency: ccy, Brand: "*", Mode: "REAL", GameID: gameID}); err != nil {
		return nil, fmt.Errorf("bng: store session: %w", err)
	}
	q := url.Values{"token": {token}, "game": {gameID}, "ts": {strconv.FormatInt(l.now().Unix(), 10)}, "platform": {platform}, "lang": {lang}}
	if cfg.Wl != "" {
		q.Set("wl", cfg.Wl)
	}
	if p.BackUrl != "" {
		q.Set("exit_url", p.BackUrl)
	}
	_, raw, err := call.Do(ctx, l.http, "GET", fmt.Sprintf("%s/%s/game/url/?%s", strings.TrimRight(base, "/"), cfg.ProjectName, q.Encode()), nil,
		map[string]string{"Accept": "application/json"})
	if err != nil {
		return nil, fmt.Errorf("bng: game runner request: %w", err)
	}
	var r struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("bng: parse game runner response: %w body=%s", err, raw)
	}
	if r.URL == "" {
		return nil, fmt.Errorf("bng: empty url in game runner response: %s", raw)
	}
	logx.WithContext(ctx).Infof("[login|bng|u=%s] launch ok game=%s platform=%s", username, gameID, platform)
	return Rsp{Username: username, GameUrl: r.URL}, nil
}
