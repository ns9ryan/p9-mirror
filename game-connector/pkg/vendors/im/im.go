// Package im is the IM (IMOne / S9) vendor, on the Operator Wallet Model: game launch (register the player, then Game/NewLaunchGame), the
// Ed25519 request signing every call to the aggregator API needs, the key exchange with IM, the session tokens its PlaceBet callbacks
// echo, and the ESports bet-log sweeper. The callbacks are in internal/logic/im.
package im

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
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

const Code = "IM"

// Config is t_vendor_config.settings for IM (same keys as the legacy gateway).
type Config struct {
	BaseAPIURL           string   `json:"base_api_url"`   // aggregator API base, e.g. https://<host>/im/api
	ReportAPIURL         string   `json:"report_api_url"` // Report API base (GetBetLog); falls back to base_api_url
	MerchantCode         string   `json:"merchant_code"`
	KeyId                string   `json:"key_id"`      // X-Key-Id (UUID) registered with IM through Partner/KeyAuth
	PrivateKey           string   `json:"private_key"` // operator Ed25519 private-key seed, base64url (32 bytes)
	Prefix               string   `json:"prefix"`      // player-id prefix registered with IM ("" = the account name as it is)
	DefaultProductWallet int      `json:"default_product_wallet"`
	DefaultLang          string   `json:"default_lang"`
	DefaultCurrency      string   `json:"default_currency"`
	RegisterPassword     string   `json:"register_password"`
	AllowedIPs           []string `json:"allowed_ips"` // inbound callback IP allowlist; empty = allow all
}

func (c *Config) Validate() error { return nil }

// IPAllowed is the inbound callback allowlist: an empty list allows every address.
func (c Config) IPAllowed(ip string) bool {
	return len(c.AllowedIPs) == 0 || slices.Contains(c.AllowedIPs, ip)
}

const (
	registerPath = "/Player/Register"
	launchPath   = "/Game/NewLaunchGame"
	getKeyPath   = "/Partner/GetKey"
)

// ---- signing --------------------------------------------------------------------------------------

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// SignedHeaders returns the headers of an outbound aggregator API call: Content-Type plus the five Ed25519 signature headers (X-Key-Id,
// X-Signature, X-Timestamp, X-Nonce, X-Content-SHA256). endpointPath is the API endpoint path only (for example "/Player/Register"), not
// the full URL path: IM verifies against the path its API service sees, behind a gateway that strips the base_api_url prefix, so signing
// the full path gets 801 Invalid Signature.
func SignedHeaders(endpointPath string, cfg Config, body []byte) (map[string]string, error) {
	h, err := buildSignedHeaders("POST", endpointPath, "", cfg.KeyId, cfg.PrivateKey, body, time.Now(), newUUID())
	if err != nil {
		return nil, err
	}
	h["Content-Type"] = "application/json"
	return h, nil
}

// buildSignedHeaders signs the canonical request string with the operator Ed25519 seed. privKeyB64 is the seed (32 bytes), base64url.
func buildSignedHeaders(method, canonicalURI, rawQuery, keyID, privKeyB64 string, body []byte, now time.Time, nonce string) (map[string]string, error) {
	seed, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(privKeyB64, "="))
	if err != nil {
		return nil, fmt.Errorf("im: decode private key: %w", err)
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("im: private key must be a %d-byte base64url seed, got %d", ed25519.SeedSize, len(seed))
	}
	sum := sha256.Sum256(body)
	bodyHash := base64.RawURLEncoding.EncodeToString(sum[:])
	ts := strconv.FormatInt(now.UnixMilli(), 10)

	// the canonical request string: METHOD, CanonicalUri, CanonicalQueryString, BodyHash, Timestamp, Nonce, KeyId, joined by "\n"
	canonical := strings.Join([]string{strings.ToUpper(method), canonicalURI, canonicalQuery(rawQuery), bodyHash, ts, nonce, keyID}, "\n")
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), []byte(canonical))
	return map[string]string{
		"X-Key-Id":         keyID,
		"X-Signature":      base64.RawURLEncoding.EncodeToString(sig),
		"X-Timestamp":      ts,
		"X-Nonce":          nonce,
		"X-Content-SHA256": bodyHash,
	}, nil
}

// OperatorPublicKey is the operator Ed25519 public key (base64url, unpadded) derived from the configured private key seed: the value
// GET /im/GetKey publishes to IM.
func OperatorPublicKey(cfg Config) (string, error) {
	seed, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(cfg.PrivateKey, "="))
	if err != nil {
		return "", fmt.Errorf("im: decode private key: %w", err)
	}
	if len(seed) != ed25519.SeedSize {
		return "", fmt.Errorf("im: private key must be a %d-byte base64url seed, got %d", ed25519.SeedSize, len(seed))
	}
	return base64.RawURLEncoding.EncodeToString(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)), nil
}

// verifySignature validates an inbound Ed25519-signed request against pubKeyB64: the five headers are present, X-Timestamp is within 30
// seconds, the body hash matches, and X-Signature verifies over the rebuilt canonical string. There is no X-Nonce replay store: the
// signature and the 30 second window are enough for the rare KeyAuth call.
func verifySignature(method, path, rawQuery string, body []byte, hdr http.Header, pubKeyB64 string, now time.Time) error {
	keyID := hdr.Get("X-Key-Id")
	sigB64 := hdr.Get("X-Signature")
	ts := hdr.Get("X-Timestamp")
	nonce := hdr.Get("X-Nonce")
	bodyHash := strings.TrimRight(hdr.Get("X-Content-SHA256"), "=")
	if keyID == "" || sigB64 == "" || ts == "" || nonce == "" || bodyHash == "" {
		return errors.New("im: missing signature header")
	}
	tsMs, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return fmt.Errorf("im: bad X-Timestamp %q", ts)
	}
	if d := now.Sub(time.UnixMilli(tsMs)); d > 30*time.Second || d < -30*time.Second {
		return fmt.Errorf("im: X-Timestamp outside 30s window (skew %s)", d)
	}
	sum := sha256.Sum256(body)
	if base64.RawURLEncoding.EncodeToString(sum[:]) != bodyHash {
		return errors.New("im: body hash mismatch")
	}
	pub, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(pubKeyB64, "="))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("im: bad public key")
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return fmt.Errorf("im: bad X-Signature encoding: %w", err)
	}
	canonical := strings.Join([]string{strings.ToUpper(method), path, canonicalQuery(rawQuery), bodyHash, ts, nonce, keyID}, "\n")
	if !ed25519.Verify(pub, []byte(canonical), sig) {
		return errors.New("im: signature verify failed")
	}
	return nil
}

// canonicalQuery sorts params by key then value and rejoins them "k=v&k2=v2", dropping "=" for a valueless key.
func canonicalQuery(raw string) string {
	if raw == "" {
		return ""
	}
	var pairs [][2]string
	for _, p := range strings.Split(raw, "&") {
		if p == "" {
			continue
		}
		k, v, _ := strings.Cut(p, "=")
		pairs = append(pairs, [2]string{k, v})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i][0] != pairs[j][0] {
			return pairs[i][0] < pairs[j][0]
		}
		return pairs[i][1] < pairs[j][1]
	})
	var b strings.Builder
	for i, kv := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(kv[0])
		if kv[1] != "" {
			b.WriteByte('=')
			b.WriteString(kv[1])
		}
	}
	return b.String()
}

// ---- IM's answers ---------------------------------------------------------------------------------

// flexCode is IM's response "Code": the samples send it both as 0 and as "0".
type flexCode string

func (f *flexCode) UnmarshalJSON(b []byte) error {
	*f = flexCode(strings.Trim(string(b), `"`))
	return nil
}

type apiRsp struct {
	Code         flexCode `json:"Code"`
	Message      string   `json:"Message"`
	GameUrl      string   `json:"GameUrl"`
	SessionToken string   `json:"SessionToken"`
	TTL          int      `json:"TTL"`
}

func (r apiRsp) ok() bool { return r.Code == "0" || r.Code == "" }

// imKey is one entry of Partner/GetKey.
type imKey struct {
	KeyId     string `json:"KeyId"`
	Algorithm string `json:"Algorithm"`
	PublicKey string `json:"PublicKey"`
}

type getKeyRsp struct {
	Keys    []imKey  `json:"Keys"`
	Code    flexCode `json:"Code"`
	Message string   `json:"Message"`
}

// ---- state: session tokens ------------------------------------------------------------------------

// State keeps the session tokens IM issues at launch and echoes in every PlaceBet, under the legacy keys. They are scoped per player and
// per game and expire after the launch response's TTL.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

func sessionKey(playerID, gameID string) string {
	return "wallet:wallet:im:session:" + playerID + ":" + gameID
}

// SetSession stores the token with the vendor-supplied TTL (seconds); a TTL of 0 or less is a day, so a missing TTL never means "expired
// at once".
func (s *State) SetSession(ctx context.Context, playerID, gameID, token string, ttlSec int) error {
	if ttlSec <= 0 {
		ttlSec = int((24 * time.Hour).Seconds())
	}
	return s.rds.SetexCtx(ctx, sessionKey(playerID, gameID), token, ttlSec)
}

// Session returns the stored token, or "" when absent or expired.
func (s *State) Session(ctx context.Context, playerID, gameID string) string {
	v, _ := s.rds.GetCtx(ctx, sessionKey(playerID, gameID))
	return v
}

// ---- client: key exchange -------------------------------------------------------------------------

// Client verifies the signed KeyAuth call IM makes.
type Client struct {
	cfg  *vendorcfg.Store
	http call.HTTPDoer
	now  func() time.Time
}

func NewClient(cfg *vendorcfg.Store, h call.HTTPDoer) *Client {
	return &Client{cfg: cfg, http: h, now: time.Now}
}

// Config loads the vendor's settings.
func (c *Client) Config(ctx context.Context) (Config, error) {
	return vendorcfg.Load[Config](ctx, c.cfg, Code)
}

// VerifyInbound checks an inbound IM-signed request (POST /im/KeyAuth): it fetches IM's public keys (Partner/GetKey) and verifies
// X-Signature against the key named by the request's X-Key-Id.
func (c *Client) VerifyInbound(ctx context.Context, cfg Config, method, path, rawQuery string, body []byte, hdr http.Header) error {
	keyID := hdr.Get("X-Key-Id")
	if keyID == "" {
		return errors.New("im: missing X-Key-Id")
	}
	keys, err := c.fetchKeys(ctx, cfg)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.KeyId == keyID {
			return verifySignature(method, path, rawQuery, body, hdr, k.PublicKey, c.now())
		}
	}
	return fmt.Errorf("im: no IM public key for id=%s", keyID)
}

// fetchKeys pulls IM's current and pending public keys (Partner/GetKey, which needs no signature headers).
func (c *Client) fetchKeys(ctx context.Context, cfg Config) ([]imKey, error) {
	b, _ := json.Marshal(map[string]string{"MerchantCode": cfg.MerchantCode})
	_, resp, err := call.PostJSON(ctx, c.http, strings.TrimRight(cfg.BaseAPIURL, "/")+getKeyPath, b, nil)
	if err != nil {
		return nil, fmt.Errorf("im: Partner/GetKey: %w", err)
	}
	var r getKeyRsp
	if err := json.Unmarshal(resp, &r); err != nil {
		return nil, fmt.Errorf("im: parse Partner/GetKey response: %w body=%s", err, string(resp))
	}
	if !(r.Code == "0" || r.Code == "") {
		return nil, fmt.Errorf("im: Partner/GetKey failed code=%s msg=%s", r.Code, r.Message)
	}
	return r.Keys, nil
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
	ValidateGame(ctx context.Context, venKey string) error
	GameInfo(ctx context.Context, venKey, parentVenCode string) (cat int64, venGameID string, err error)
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

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, st *State, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, state: st, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username  string `json:"username"`
	GameUrl   string `json:"game_url"`
	ExpiresIn int    `json:"expires_in"` // the session token TTL, seconds
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// ParseGameVenKey splits a game_ven_key. The normal form is the bare game code (for example "ESPORTSBULL"), identical to t_game.ven_key
// and to the "GameId" IM sends in wallet callbacks; the numeric ProductWallet then comes from the catalogue row's ven_game_id. The legacy
// form "<productWalletCode>:<gameCode>" (for example "101:imgameS2201") is still accepted: its prefix is the ProductWallet.
func ParseGameVenKey(key string, defProduct int) (productWallet int, gameCode string) {
	if i := strings.IndexByte(key, ':'); i > 0 {
		if pw, err := strconv.Atoi(key[:i]); err == nil {
			return pw, key[i+1:]
		}
	}
	return defProduct, key
}

// resolveProductWallet picks the numeric ProductWallet for a launch: the catalogue row's ven_game_id wins, then a legacy
// "<pw>:<code>" prefix, then the config. 0 means none is usable, which is fatal.
func resolveProductWallet(venGameID string, keyPW, defPW int) int {
	if pw, err := strconv.Atoi(strings.TrimSpace(venGameID)); err == nil && pw > 0 {
		return pw
	}
	if keyPW > 0 {
		return keyPW
	}
	return defPW
}

func registerPassword(configured, account string) string {
	if configured != "" {
		return configured
	}
	p := "im" + account
	if len(p) < 5 {
		p += "00000"
	}
	if len(p) > 40 {
		p = p[:40]
	}
	return p
}

// post sends a signed call to the aggregator API and decodes the answer.
func (l *Launcher) post(ctx context.Context, cfg Config, path string, body any) (apiRsp, error) {
	b, _ := json.Marshal(body)
	headers, err := SignedHeaders(path, cfg, b)
	if err != nil {
		return apiRsp{}, err
	}
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.BaseAPIURL, "/")+path, b, headers)
	if err != nil {
		return apiRsp{}, err
	}
	var r apiRsp
	if err := json.Unmarshal(raw, &r); err != nil {
		return apiRsp{}, fmt.Errorf("parse response: %w body=%s", err, string(raw))
	}
	return r, nil
}

// Launch registers the player with IM (idempotent), calls Game/NewLaunchGame and returns the game URL. The SessionToken that comes back is
// stored per player and per game code, for the PlaceBet validation.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" || cfg.MerchantCode == "" {
		return nil, errors.New("im: base_api_url/merchant_code not configured")
	}
	if cfg.KeyId == "" || cfg.PrivateKey == "" {
		return nil, errors.New("im: key_id/private_key not configured (aggregator API requires Ed25519 request signing)")
	}
	account := p.Username
	if account == "" {
		id, _ := strconv.ParseInt(p.UserId, 10, 64)
		account = "user" + strconv.FormatInt(id, 10)
	}
	playerID := cfg.Prefix + account

	defCurrency := cfg.DefaultCurrency
	if defCurrency == "" {
		defCurrency = "USD"
	}
	ccy := currency.Normalize(defCurrency)
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("im: %w", err)
		}
	}
	lang := p.Language
	if lang == "" {
		lang = cfg.DefaultLang
	}
	if lang == "" {
		lang = "en"
	}

	keyPW, gameCode := ParseGameVenKey(p.GameVenKey, 0)
	if gameCode == "" {
		return nil, errors.New("im: game_ven_key carries no game code")
	}
	// The catalogue is authoritative for both the game code and the ProductWallet: a missing or paused row fails the login here rather
	// than after a Player/Register and an IM 538.
	if err := l.catalog.ValidateGame(ctx, gameCode); err != nil {
		return nil, fmt.Errorf("im: game %q: %w", gameCode, err)
	}
	_, venGameID, err := l.catalog.GameInfo(ctx, gameCode, Code)
	if err != nil {
		return nil, fmt.Errorf("im: game %q: %w", gameCode, err)
	}
	productWallet := resolveProductWallet(venGameID, keyPW, cfg.DefaultProductWallet)
	if productWallet == 0 {
		return nil, fmt.Errorf("im: product wallet unknown for game %q (set t_game.ven_game_id to the numeric IM ProductWallet, e.g. 401)", gameCode)
	}
	ip := p.Ip
	if ip == "" {
		ip = "0.0.0.0"
	}

	r, err := l.post(ctx, cfg, registerPath, map[string]string{
		"MerchantCode": cfg.MerchantCode, "PlayerId": playerID, "Currency": ccy, "Password": registerPassword(cfg.RegisterPassword, account),
	})
	if err != nil {
		return nil, fmt.Errorf("im: register: %w", err)
	}
	// 0 = registered, 503 = already exists: both leave a usable player (503 can also be a currency clash for an id that exists, which
	// shows later as a launch failure).
	if !r.ok() && r.Code != "503" {
		return nil, fmt.Errorf("im: register failed code=%s msg=%s", r.Code, r.Message)
	}

	launchBody := map[string]any{
		"MerchantCode": cfg.MerchantCode, "PlayerId": playerID, "GameCode": gameCode, "Language": lang, "IpAddress": ip,
		"ProductWallet": productWallet, "IsDownload": 0,
	}
	if p.BackUrl != "" {
		launchBody["LobbyURL"] = p.BackUrl
	}
	rsp, err := l.post(ctx, cfg, launchPath, launchBody)
	if err != nil {
		return nil, fmt.Errorf("im: launch: %w", err)
	}
	if !rsp.ok() {
		return nil, fmt.Errorf("im: launch failed code=%s msg=%s", rsp.Code, rsp.Message)
	}
	if rsp.GameUrl == "" {
		return nil, errors.New("im: empty GameUrl in launch response")
	}
	if rsp.SessionToken != "" && rsp.SessionToken != "NA" {
		// Stored per game and per player: the PlaceBet callback keys off IM's wallet "GameId", which is not guaranteed to equal the
		// launch "GameCode". The player-scoped entry ("-") is the fallback when the GameId lookup misses.
		_ = l.state.SetSession(ctx, playerID, gameCode, rsp.SessionToken, rsp.TTL)
		_ = l.state.SetSession(ctx, playerID, "-", rsp.SessionToken, rsp.TTL)
	}
	logx.WithContext(ctx).Infof("[login|im|u=%s] launch ok player=%s product=%d game=%s ttl=%d", account, playerID, productWallet, gameCode, rsp.TTL)
	return Rsp{Username: account, GameUrl: rsp.GameUrl, ExpiresIn: rsp.TTL}, nil
}
