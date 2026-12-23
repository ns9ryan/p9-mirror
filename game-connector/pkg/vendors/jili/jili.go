// Package jili is the JILI vendor: game launch, the launch tokens its callbacks carry, and the Redis state of its
// table-game sessions. Its wallet callbacks are in internal/logic/jili.
package jili

import (
	"context"
	"crypto/md5"
	"crypto/rand"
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

// Code is the vendor code JILI is registered under (t_vendor_config and the wallet service).
const Code = "S9JILI"

const defaultLang = "en-US"

// Config is t_vendor_config.settings for JILI (same keys as the legacy gateway). Inbound calls are authenticated by the
// launch token or userId, plus optional HTTP Basic (an empty callback_user turns Basic auth off).
type Config struct {
	ApiURL       string `json:"api_url"`
	AgentID      string `json:"agent_id"`
	AgentKey     string `json:"agent_key"`
	CallbackUser string `json:"callback_user"`
	CallbackPass string `json:"callback_pass"`
}

func (c *Config) Validate() error { return nil }

// ---- state ----------------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

const (
	tokenTTL = 26 * time.Hour
	sessTTL  = 72 * time.Hour
)

// Session is the player a launch token stands for.
type Session struct {
	Username string `json:"u"`
	Currency string `json:"c"`
}

// Sess is the state of one table-game session. Each type-1 bet is its own order (order key = round, round no = session id);
// type 2 settles every bet still open at once.
type Sess struct {
	GameID  string             `json:"g"`
	Open    map[string]float64 `json:"o"`  // bet round -> stake booked (the preserve, or betAmount)
	Order   []string           `json:"od"` // bet rounds in arrival order (the payout rides on the first open one)
	Cancel  map[string]bool    `json:"cx"` // bet rounds cancelled (also tombstones for a cancel that came before its bet)
	Settled bool               `json:"s"`
	Paid    bool               `json:"p"` // the payout was credited already (retry-safe across a partial settle)
}

// State keeps launch tokens, session state and cancel tombstones under the legacy keys, so a state written by either gateway
// is honoured by both.
type State struct{ kv KV }

func NewState(kv KV) *State { return &State{kv: kv} }

func tokenKey(token string) string        { return "wallet:wallet:jili:token:" + token }
func cancelKey(user, round string) string { return "wallet:wallet:jili:cx:" + user + ":" + round }
func sessKey(user, sid string) string     { return "wallet:wallet:jili:sess:" + user + ":" + sid }

func (s *State) SaveToken(ctx context.Context, token string, sess Session) error {
	if token == "" {
		return errors.New("token is required")
	}
	b, _ := json.Marshal(sess)
	return s.kv.Set(ctx, tokenKey(token), string(b), tokenTTL)
}

// Token returns false when the token is unknown or expired.
func (s *State) Token(ctx context.Context, token string) (*Session, bool) {
	v, ok, err := s.kv.Get(ctx, tokenKey(token))
	if err != nil || !ok {
		return nil, false
	}
	var sess Session
	if json.Unmarshal([]byte(v), &sess) != nil {
		return nil, false
	}
	return &sess, true
}

// MarkCancelled tombstones a cancelBet that arrived before its bet ("the operator could receive the cancel before the bet"),
// so the late bet is refused instead of booked.
func (s *State) MarkCancelled(ctx context.Context, user, round string) {
	_ = s.kv.Set(ctx, cancelKey(user, round), "1", sessTTL)
}

func (s *State) IsCancelled(ctx context.Context, user, round string) bool {
	_, ok, err := s.kv.Get(ctx, cancelKey(user, round))
	return err == nil && ok
}

// Sess returns the session's state; an unknown one is empty.
func (s *State) Sess(ctx context.Context, user, sid string) *Sess {
	empty := &Sess{Open: map[string]float64{}, Cancel: map[string]bool{}}
	v, ok, err := s.kv.Get(ctx, sessKey(user, sid))
	if err != nil || !ok {
		return empty
	}
	var out Sess
	if json.Unmarshal([]byte(v), &out) != nil {
		return empty
	}
	if out.Open == nil {
		out.Open = map[string]float64{}
	}
	if out.Cancel == nil {
		out.Cancel = map[string]bool{}
	}
	return &out
}

func (s *State) SaveSess(ctx context.Context, user, sid string, sess *Sess) {
	b, err := json.Marshal(sess)
	if err != nil {
		return
	}
	_ = s.kv.Set(ctx, sessKey(user, sid), string(b), sessTTL)
}

// ---- launch ---------------------------------------------------------------------------------------

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// KeyG is MD5(yyMMd (UTC-4) + AgentId + AgentKey); the day is not zero-padded (manual section 1).
func KeyG(now time.Time, agentID, agentKey string) string {
	t := now.In(time.FixedZone("UTC-4", -4*3600))
	return md5Hex(fmt.Sprintf("%s%d%s%s", t.Format("0601"), t.Day(), agentID, agentKey))
}

// SignKey is rand6 + MD5(query + keyG) + rand6; JILI ignores the random pads.
func SignKey(query, kg string, pad string) string {
	if len(pad) < 12 {
		pad = pad + strings.Repeat("0", 12-len(pad))
	}
	return pad[:6] + md5Hex(query+kg) + pad[6:12]
}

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
	now     func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, s *State, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, state: s, http: h, now: time.Now}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch mints our token, saves it (JILI echoes it on every callback) and asks LoginWithoutRedirect for the one-shot game url.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.ApiURL == "" || cfg.AgentID == "" || cfg.AgentKey == "" {
		return nil, errors.New("jili: api_url / agent_id / agent_key not configured")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("jili: game_ven_key (GameId) is required")
	}
	account := p.Username
	if account == "" {
		account = "user" + p.UserId
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("jili: %w", err)
		}
	}
	lang := l.catalog.Lang(ctx, Code, p.Language, defaultLang)

	nb := make([]byte, 22)
	if _, err := rand.Read(nb); err != nil {
		return nil, err
	}
	pads := hex.EncodeToString(nb)
	token := pads[:32]
	if err := l.state.SaveToken(ctx, token, Session{Username: account, Currency: ccy}); err != nil {
		return nil, fmt.Errorf("jili: store session failed: %w", err)
	}

	// the key covers Token, GameId, Lang, AgentId in that order; HomeUrl is not signed
	query := fmt.Sprintf("Token=%s&GameId=%s&Lang=%s&AgentId=%s", token, p.GameVenKey, lang, cfg.AgentID)
	form := url.Values{}
	form.Set("Token", token)
	form.Set("GameId", p.GameVenKey)
	form.Set("Lang", lang)
	form.Set("AgentId", cfg.AgentID)
	form.Set("Key", SignKey(query, KeyG(l.now(), cfg.AgentID, cfg.AgentKey), pads[32:]))
	if p.BackUrl != "" {
		form.Set("HomeUrl", p.BackUrl)
	}
	apiURL := strings.TrimRight(cfg.ApiURL, "/") + "/singleWallet/LoginWithoutRedirect"
	_, raw, err := call.Do(ctx, l.http, http.MethodPost, apiURL, []byte(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return nil, fmt.Errorf("jili: LoginWithoutRedirect failed: %w", err)
	}
	var resp struct {
		ErrorCode int    `json:"ErrorCode"`
		Message   string `json:"Message"`
		Data      string `json:"Data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		logx.WithContext(ctx).Errorf("[login|jili|u=%s] unmarshal response failed: %v body=%s", account, err, raw)
		return nil, fmt.Errorf("jili: parse response: %w", err)
	}
	if resp.ErrorCode != 0 || resp.Data == "" {
		return nil, fmt.Errorf("jili: ErrorCode=%d Message=%s", resp.ErrorCode, resp.Message)
	}
	return Rsp{Username: account, GameUrl: resp.Data}, nil
}
