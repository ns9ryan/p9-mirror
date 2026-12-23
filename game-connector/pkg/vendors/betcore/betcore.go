// Package betcore is the BETCORE vendor (BETCORE API v2; TVBET, BetOnGames and ElCasino are its sub-brands): game launch, the state its
// callbacks need, the client that reports results back to BETCORE, and the check of its RS256 JWT callbacks. The callbacks are in
// internal/logic/betcore.
//
// BETCORE needs no outbound launch call: the web frame is opened with a one-time refresh token that BETCORE trades through our
// /users/auth callback. Calls to BETCORE carry a Bearer token from POST {api_url}/auth/token; its callbacks are verified against the keys
// of {api_url}/auth/jwks.
package betcore

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/golang-jwt/jwt/v5"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

const Code = "BETCORE"

// BETCORE error codes (ErrorCode in every response and accept request).
const (
	CodeOK               = 200
	CodeInsufficient     = 103
	CodeUserNotFound     = 102145
	CodeBadAmount        = 103801
	CodeAddTxFailed      = 102823
	CodeBetNotFound      = 102913
	CodeTxExists         = 103804
	CodeBadRequest       = 103752
	CodeGeneralErr       = 103799
	CodeTokenInvalid     = 103805
	CodeJWTInvalid       = 103811
	CodeRequestDataError = 103753
)

// Config is t_vendor_config.settings for BETCORE (same keys as the legacy gateway).
type Config struct {
	ApiURL          string `json:"api_url"` // e.g. https://tvbetapiproxy.top/mis-api/api/v2
	PartnerClientID string `json:"partner_client_id"`
	Secret          string `json:"secret"`
	FrameURL        string `json:"frame_url"` // the web frame host players are sent to
	Category        string `json:"category"`  // optional: LiveGames / BetOnGames / ElCasino
}

func (c *Config) Validate() error { return nil }

// ---- wire types -----------------------------------------------------------------------------------

// Resp is the answer to a callback.
type Resp struct {
	ErrorCode int    `json:"ErrorCode"`
	Message   string `json:"Message"`
	Value     any    `json:"Value"`
}

// AcceptReq is the body of POST /payments/accept, /rollbacks/accept and /cashback-payments/accept.
type AcceptReq struct {
	ErrorCode int    `json:"ErrorCode"`
	Message   string `json:"Message"`
	Value     any    `json:"Value"`
}

type AcceptValue struct {
	BetId                int64  `json:"BetId"`
	TransactionType      int    `json:"TransactionType,omitempty"`
	Amount               string `json:"Amount,omitempty"`
	TaxAmount            string `json:"TaxAmount,omitempty"`
	PartnerTransactionId string `json:"PartnerTransactionId,omitempty"`
}

type CashbackAcceptValue struct {
	CashbackId           int64  `json:"CashbackId"`
	PartnerUserId        string `json:"PartnerUserId"`
	TransactionType      int    `json:"TransactionType,omitempty"`
	Amount               string `json:"Amount,omitempty"`
	TaxAmount            string `json:"TaxAmount,omitempty"`
	PartnerTransactionId string `json:"PartnerTransactionId,omitempty"`
}

type tokenRsp struct {
	ErrorCode int    `json:"ErrorCode"`
	Message   string `json:"Message"`
	Value     struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	} `json:"Value"`
}

type jwk struct {
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// ---- state ----------------------------------------------------------------------------------------

// User is what a BETCORE refresh token resolves to.
type User struct {
	PlayerID string `json:"player_id"`
	Currency string `json:"currency"`
}

// Bet is the per-bet state BETCORE callbacks need but do not carry: payments/make has no currency, and rollbacks/make and
// payments/info identify the bet by BetId only.
type Bet struct {
	PlayerID string  `json:"player_id"`
	Currency string  `json:"currency"`
	GameKey  string  `json:"game_key"` // t_game.ven_key the bet was placed under
	Stake    float64 `json:"stake"`
	Payout   float64 `json:"payout"` // the cumulative payout booked on the wallet order
	Settled  bool    `json:"settled"`
	Canceled bool    `json:"canceled"`
	Txs      []Tx    `json:"txs,omitempty"`
}

// Tx is one processed transaction, replayed by /payments/info.
type Tx struct {
	TransID string `json:"trans_id"`
	Type    int    `json:"type"`
	Amount  string `json:"amount"`
	Created int64  `json:"created"`
}

const (
	refreshTTL = 24 * time.Hour
	betTTL     = 30 * 24 * time.Hour
)

// State keeps BETCORE's Redis keys, the legacy ones, so both gateways read the same state.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

func refreshKey(token string) string { return "betcore:refresh:" + token }
func betKey(id int64) string         { return fmt.Sprintf("betcore:bet:%d", id) }
func userKey(player string) string   { return "betcore:user:" + player }
func gameKey(player string) string   { return "betcore:game:" + player }

func (s *State) SetRefresh(ctx context.Context, token string, u User) error {
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	return s.rds.SetexCtx(ctx, refreshKey(token), string(b), int(refreshTTL/time.Second))
}

// TakeRefresh reads and revokes a refresh token in one step (they are one-time use). It returns (nil, nil) when the token is unknown
// or already used.
func (s *State) TakeRefresh(ctx context.Context, token string) (*User, error) {
	v, err := s.rds.GetDelCtx(ctx, refreshKey(token))
	if errors.Is(err, redis.Nil) || (err == nil && v == "") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var u User
	if err := json.Unmarshal([]byte(v), &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// SetUserCurrency remembers the player's currency for /users/data (which carries only PartnerUserId).
func (s *State) SetUserCurrency(ctx context.Context, player, ccy string) error {
	return s.rds.SetexCtx(ctx, userKey(player), ccy, int(betTTL/time.Second))
}

// UserCurrency returns "" when unknown.
func (s *State) UserCurrency(ctx context.Context, player string) string {
	v, _ := s.rds.GetCtx(ctx, userKey(player))
	return v
}

// SetUserGame remembers the game the player launched; callbacks carry no game id.
func (s *State) SetUserGame(ctx context.Context, player, game string) error {
	return s.rds.SetexCtx(ctx, gameKey(player), game, int(betTTL/time.Second))
}

// UserGame returns "" when the player has not launched a game.
func (s *State) UserGame(ctx context.Context, player string) string {
	v, _ := s.rds.GetCtx(ctx, gameKey(player))
	return v
}

// Bet returns (nil, nil) when the bet has not been booked.
func (s *State) Bet(ctx context.Context, id int64) (*Bet, error) {
	v, err := s.rds.GetCtx(ctx, betKey(id))
	if errors.Is(err, redis.Nil) || (err == nil && v == "") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var b Bet
	if err := json.Unmarshal([]byte(v), &b); err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *State) SetBet(ctx context.Context, id int64, b *Bet) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return s.rds.SetexCtx(ctx, betKey(id), string(raw), int(betTTL/time.Second))
}

// ---- client: Bearer token, accept, JWT verification -----------------------------------------------

// Client talks to BETCORE and verifies its callbacks. One per process: it caches the Bearer token and the public keys.
type Client struct {
	cfg  *vendorcfg.Store
	http call.HTTPDoer
	now  func() time.Time

	// The token and the keys have separate locks: verifying a request with a known key must never wait behind a token refresh.
	tokenMu  sync.Mutex
	token    string
	tokenExp time.Time

	keysMu    sync.Mutex
	keys      map[string]*rsa.PublicKey
	keysFetch time.Time
	fetchMu   sync.Mutex // serialises JWKS refetches, so a burst of unknown kids fetches once

	// AcceptBackoff is the first wait between accept attempts (it grows with each).
	AcceptBackoff time.Duration
}

func NewClient(cfg *vendorcfg.Store, h call.HTTPDoer) *Client {
	return &Client{cfg: cfg, http: h, now: time.Now, keys: map[string]*rsa.PublicKey{}, AcceptBackoff: 500 * time.Millisecond}
}

// Config loads the vendor's settings.
func (c *Client) Config(ctx context.Context) (Config, error) {
	return vendorcfg.Load[Config](ctx, c.cfg, Code)
}

func apiURL(cfg Config, path string) string { return strings.TrimRight(cfg.ApiURL, "/") + path }

// bearer returns the cached client token, requesting a new one when force is set or it has expired.
func (c *Client) bearer(ctx context.Context, cfg Config, force bool) (string, error) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if !force && c.token != "" && c.now().Before(c.tokenExp) {
		return c.token, nil
	}
	cid, err := json.Number(cfg.PartnerClientID).Int64()
	if err != nil {
		return "", fmt.Errorf("partner_client_id not numeric: %w", err)
	}
	body, _ := json.Marshal(map[string]any{"PartnerClientId": cid, "Secret": cfg.Secret})
	status, rb, err := call.PostJSON(ctx, c.http, apiURL(cfg, "/auth/token"), body, nil)
	if err != nil {
		return "", err
	}
	var rsp tokenRsp
	if err := json.Unmarshal(rb, &rsp); err != nil || rsp.ErrorCode != CodeOK || rsp.Value.AccessToken == "" {
		return "", fmt.Errorf("auth/token status=%d code=%d msg=%s", status, rsp.ErrorCode, rsp.Message)
	}
	c.token = rsp.Value.AccessToken
	c.tokenExp = c.now().Add(time.Duration(rsp.Value.ExpiresIn)*time.Second - time.Minute)
	return c.token, nil
}

// post sends JSON to a BETCORE endpoint with the Bearer token, refreshing the token once on HTTP 401.
func (c *Client) post(ctx context.Context, cfg Config, path string, payload any) (int, []byte, error) {
	body, _ := json.Marshal(payload)
	for attempt := 0; ; attempt++ {
		tk, err := c.bearer(ctx, cfg, attempt > 0)
		if err != nil {
			return 0, nil, err
		}
		status, rb, err := call.PostJSON(ctx, c.http, apiURL(cfg, path), body, map[string]string{"Authorization": "Bearer " + tk})
		if err != nil || status != http.StatusUnauthorized || attempt > 0 {
			return status, rb, err
		}
	}
}

// Accept reports a transaction result to BETCORE. It must land within 30 seconds of the make request, so it tries up to four times, with
// a short growing wait, on transport errors and on answers that are not 200.
func (c *Client) Accept(ctx context.Context, cfg Config, path string, key int64, req AcceptReq) {
	for i := 0; i < 4; i++ {
		status, rb, err := c.post(ctx, cfg, path, req)
		if err == nil {
			var rsp Resp
			_ = json.Unmarshal(rb, &rsp)
			if status == http.StatusOK && (rsp.ErrorCode == CodeOK || rsp.ErrorCode == CodeTxExists) {
				return
			}
			err = fmt.Errorf("status=%d code=%d msg=%s", status, rsp.ErrorCode, rsp.Message)
		}
		logx.WithContext(ctx).Infof("[cb|betcore|k=%d] %s attempt %d failed: %v", key, path, i+1, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(i+1) * c.AcceptBackoff):
		}
	}
	logx.WithContext(ctx).Errorf("[cb|betcore|k=%d] %s gave up (code=%d)", key, path, req.ErrorCode)
}

func (c *Client) cachedKey(kid string) (*rsa.PublicKey, bool) {
	c.keysMu.Lock()
	defer c.keysMu.Unlock()
	k := c.keys[kid]
	return k, k != nil
}

// publicKey returns BETCORE's signing key for kid, (re)fetching /auth/jwks when it is unknown (at most once a minute, so a forged kid
// cannot turn into a request flood).
func (c *Client) publicKey(ctx context.Context, cfg Config, kid string) (*rsa.PublicKey, error) {
	if k, ok := c.cachedKey(kid); ok {
		return k, nil
	}
	c.fetchMu.Lock()
	defer c.fetchMu.Unlock()
	if k, ok := c.cachedKey(kid); ok { // another request fetched it while this one waited
		return k, nil
	}
	c.keysMu.Lock()
	recent := c.now().Sub(c.keysFetch) <= time.Minute
	c.keysMu.Unlock()
	if recent {
		return nil, errors.New("unknown kid")
	}

	tk, err := c.bearer(ctx, cfg, false)
	if err != nil {
		return nil, err
	}
	_, rb, err := call.Do(ctx, c.http, http.MethodGet, apiURL(cfg, "/auth/jwks"), nil, map[string]string{"Authorization": "Bearer " + tk})
	if err != nil {
		return nil, err
	}
	// Value is {"Keys":[...]} per the sample, or a single key per the field table: accept both.
	var rsp struct {
		Value struct {
			Keys []jwk `json:"Keys"`
			jwk
		} `json:"Value"`
	}
	if err := json.Unmarshal(rb, &rsp); err != nil {
		return nil, err
	}
	list := rsp.Value.Keys
	if rsp.Value.N != "" {
		list = append(list, rsp.Value.jwk)
	}
	fresh := map[string]*rsa.PublicKey{}
	for _, j := range list {
		n, err1 := base64.RawURLEncoding.DecodeString(j.N)
		e, err2 := base64.RawURLEncoding.DecodeString(j.E)
		if err1 != nil || err2 != nil {
			continue
		}
		fresh[j.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if len(fresh) == 0 {
		return nil, errors.New("jwks empty")
	}
	c.keysMu.Lock()
	c.keys, c.keysFetch = fresh, c.now()
	c.keysMu.Unlock()
	if k, ok := c.cachedKey(kid); ok {
		return k, nil
	}
	return nil, errors.New("unknown kid")
}

// VerifyJWT validates a BETCORE-signed request body (RS256, our client id) and returns the "data" claim as raw JSON. The body is the JWT
// itself, possibly wrapped in JSON quotes.
func (c *Client) VerifyJWT(ctx context.Context, cfg Config, body []byte) (json.RawMessage, error) {
	raw := strings.Trim(strings.TrimSpace(string(body)), `"`)
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return c.publicKey(ctx, cfg, kid)
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithLeeway(30*time.Second), jwt.WithTimeFunc(c.now))
	if err != nil {
		return nil, err
	}
	if cid, _ := claims["client_id"].(string); cid != "PartnerClient-"+cfg.PartnerClientID {
		return nil, fmt.Errorf("client_id mismatch: %q", cid)
	}
	switch d := claims["data"].(type) {
	case string: // a JSON string that must itself be deserialized
		return json.RawMessage(d), nil
	case nil:
		return nil, errors.New("missing data claim")
	default:
		return json.Marshal(d)
	}
}

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg   *vendorcfg.Store
	cur   Currencies
	state *State
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, st *State) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, state: st}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch stores a one-time refresh token for the player and builds the web frame URL that carries it. The player is named by the user id
// (not the account name): that is what BETCORE sends back as PartnerUserId.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.FrameURL == "" || cfg.PartnerClientID == "" {
		return nil, errors.New("betcore: frame_url / partner_client_id not configured")
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("betcore: %w", err)
		}
	}

	tb := make([]byte, 16)
	if _, err := rand.Read(tb); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tb) // 32 characters, within BETCORE's [A-Za-z0-9-.]{10,1000}
	if err := l.state.SetRefresh(ctx, token, User{PlayerID: p.UserId, Currency: ccy}); err != nil {
		return nil, fmt.Errorf("betcore: store refresh token failed: %w", err)
	}

	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	q := url.Values{}
	q.Set("lng", lang)
	q.Set("clientId", cfg.PartnerClientID)
	q.Set("token", token)
	if cat := Category(cfg.Category, p.VenCode); cat != "" {
		q.Set("category", cat)
	}
	if p.BackUrl != "" {
		q.Set("exitUrl", p.BackUrl)
	}
	// BETCORE callbacks carry no game id, so remember the launched game (t_game.ven_key = BETCORE game id) and lock the frame to it with
	// singleGame, so the player cannot switch to another game mid-session.
	if gk := p.GameVenKey; gk != "" {
		if err := l.state.SetUserGame(ctx, p.UserId, gk); err != nil {
			return nil, fmt.Errorf("betcore: store launched game failed: %w", err)
		}
		q.Set("singleGame", gk)
	}
	logx.WithContext(ctx).Infof("[login|betcore|u=%s] frame url built", p.UserId)
	return Rsp{Username: p.UserId, GameUrl: strings.TrimRight(cfg.FrameURL, "/") + "/?" + q.Encode() + "#/"}, nil
}

// Category picks the frame category: the configured override, else the sub-brand named in the catalog code (BETCORE_TVBET / _ELCASINO /
// _BETONGAMES).
func Category(override, venCode string) string {
	if override != "" {
		return override
	}
	switch c := strings.ToUpper(venCode); {
	case strings.Contains(c, "ELCASINO"):
		return "ElCasino"
	case strings.Contains(c, "BETONGAMES"):
		return "BetOnGames"
	case strings.Contains(c, "TVBET"):
		return "LiveGames"
	}
	return ""
}
