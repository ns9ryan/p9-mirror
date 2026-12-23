// Package spribe is the Spribe vendor: game launch, the launch tokens its auth callback exchanges, the request signature, and
// the currency scales of its amounts. Its wallet callbacks are in internal/logic/spribe.
package spribe

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/util/money"

	"github.com/zeromicro/go-zero/core/logx"
)

// Code is the vendor code Spribe is registered under (t_vendor_config and the wallet service).
const Code = "RT775SPRIBE"

// QueueName gives the legacy Redis key wallet:spribe:settle:pending: the bets taken and not yet paid or rolled back. Spribe has
// no settled-rounds feed and may send no deposit for a loss, so a sweeper settles what is left at payout 0.
const QueueName = "spribe"

// MaxSkew is how far X-Spribe-Client-TS may drift from our clock (the replay window).
const MaxSkew = 10 * time.Minute

const tokenTTL = 4 * time.Hour

// Config is t_vendor_config.settings for Spribe (same keys as the legacy gateway). CallbackPathPrefix is put before the request
// path when a signature is verified, for a proxy that strips a path prefix before the request reaches us (Spribe signs the URI
// it called).
type Config struct {
	ClientID           string `json:"client_id"`
	ClientSecret       string `json:"client_secret"`
	OperatorKey        string `json:"operator_key"`
	LaunchURL          string `json:"launch_url"`
	CallbackPathPrefix string `json:"callback_path_prefix"`
}

func (c *Config) Validate() error { return nil }

// Sign is hex(HMAC-SHA256(secret, ts + uri + body)): the "Securing API Requests" rule.
func Sign(secret, ts, uri string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + uri))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// Verify checks the client id, the timestamp window and the signature of a callback. uri is the request path with its raw
// query string.
func (c Config) Verify(clientID, ts, sig, uri string, body []byte, now time.Time) bool {
	if c.ClientSecret == "" || clientID != c.ClientID || ts == "" || sig == "" {
		return false
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	if d := now.Sub(time.Unix(sec, 0)); d > MaxSkew || d < -MaxSkew {
		return false
	}
	return hmac.Equal([]byte(Sign(c.ClientSecret, ts, c.CallbackPathPrefix+uri, body)), []byte(strings.ToLower(sig)))
}

type uriKey struct{}

// WithURI stores the request URI (path and raw query) for the logic, which cannot see the request.
func WithURI(ctx context.Context, uri string) context.Context {
	return context.WithValue(ctx, uriKey{}, uri)
}

// URIFrom returns the URI stored by WithURI.
func URIFrom(ctx context.Context) string {
	s, _ := ctx.Value(uriKey{}).(string)
	return s
}

// ---- amounts --------------------------------------------------------------------------------------

// Spribe amounts are integers whose scale depends on the currency: fiat is 1/1000 (1 USD = 1000), crypto is 1e8 per coin
// (1 USDT = 100000000). Fiat-scale units sent for a crypto currency would make the game show the balance 100000 times too
// small. cryptoCcy is the crypto list of the spec ("Available Currencies"), matched without regard to case.
var cryptoCcy = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range strings.Fields(`ADA AMS BCH BK. BNB BSV BT. BTC BTCV BUSD CHP DAI DASH DOGE EOS ETH FC. FTN GC. GUSD
		LINK LTC NEO PAXG SC. SHIB TRX TUSD USDC USDP USDT XAUt XMR XRP mBCH mBTC mBTCV mDASH mDOGE mEOS mETH mLTC mTRX
		mXMR mXRP uBTC uBTCV uETH uLTC`) {
		m[strings.ToUpper(c)] = true
	}
	return m
}()

// cryptoMul converts the wallet's minor units (1e-4) to crypto units (1e-8).
const cryptoMul = int64(1e4)

func IsCrypto(ccy string) bool { return cryptoCcy[strings.ToUpper(ccy)] }

// ToUnits converts a balance in yuan to Spribe units for ccy. Fiat is floored so a reported balance never exceeds what the
// player holds; crypto is exact.
func ToUnits(v float64, ccy string) int64 {
	if IsCrypto(ccy) {
		return money.ToMinor(v) * cryptoMul
	}
	return money.FloorMinor(v, 3)
}

// FromUnits converts Spribe units to yuan.
func FromUnits(n int64, ccy string) float64 {
	if IsCrypto(ccy) {
		return float64(n) / 1e8
	}
	return float64(n) / 1000
}

// RecordToUnits converts a recorded amount or balance (wallet minor units) to Spribe units.
func RecordToUnits(n int64, ccy string) int64 {
	if IsCrypto(ccy) {
		return n * cryptoMul
	}
	return int64(float64(n) * 1000 / 1e4)
}

// ---- launch tokens --------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

// Token is what a launch token stands for. Spribe echoes it as user_token on auth, the only place the player is learned.
type Token struct {
	PlayerID string `json:"player_id"`
	Currency string `json:"currency"`
}

// Tokens stores launch tokens under the legacy key, so a token issued by either gateway is honoured by both. A token is kept
// after auth, since Spribe may retry it.
type Tokens struct{ kv KV }

func NewTokens(kv KV) *Tokens { return &Tokens{kv: kv} }

func tokenKey(token string) string { return "spribe:token:" + token }

func (t *Tokens) Save(ctx context.Context, token string, tok Token) error {
	if token == "" {
		return errors.New("token is required")
	}
	b, _ := json.Marshal(tok)
	return t.kv.Set(ctx, tokenKey(token), string(b), tokenTTL)
}

// Find returns nil when the token is unknown or expired.
func (t *Tokens) Find(ctx context.Context, token string) (*Token, error) {
	v, ok, err := t.kv.Get(ctx, tokenKey(token))
	if err != nil || !ok {
		return nil, err
	}
	var tok Token
	if err := json.Unmarshal([]byte(v), &tok); err != nil {
		return nil, err
	}
	return &tok, nil
}

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg    *vendorcfg.Store
	cur    Currencies
	tokens *Tokens
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, t *Tokens) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, tokens: t}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch saves a token for the player and builds the launch link; Spribe's launch is a redirect, there is no call to it:
// {launch_url}/{game}?user=&token=&lang=&currency=&operator=&return_url=. game_ven_key is Spribe's game identificator (for
// example aviator), the same value Spribe sends back as "game" on every callback.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	switch {
	case cfg.LaunchURL == "":
		return nil, errors.New("spribe: launch_url not configured")
	case cfg.OperatorKey == "":
		return nil, errors.New("spribe: operator_key not configured")
	case p.GameVenKey == "":
		return nil, errors.New("spribe: game_ven_key (game identificator) is required")
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("spribe: %w", err)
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
	token := hex.EncodeToString(nb)
	if err := l.tokens.Save(ctx, token, Token{PlayerID: p.UserId, Currency: ccy}); err != nil {
		return nil, fmt.Errorf("spribe: save token failed: %w", err)
	}
	q := url.Values{}
	q.Set("user", p.UserId)
	q.Set("token", token)
	q.Set("lang", lang)
	q.Set("currency", ccy)
	q.Set("operator", cfg.OperatorKey)
	if p.BackUrl != "" {
		q.Set("return_url", p.BackUrl)
	}
	gameURL := strings.TrimRight(cfg.LaunchURL, "/") + "/" + url.PathEscape(p.GameVenKey) + "?" + q.Encode()
	logx.WithContext(ctx).Infof("[login|spribe|u=%s] launch url built game=%s currency=%s", p.UserId, p.GameVenKey, ccy)
	return Rsp{Username: p.UserId, GameUrl: gameURL}, nil
}
