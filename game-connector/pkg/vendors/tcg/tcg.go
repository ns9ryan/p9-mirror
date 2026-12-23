// Package tcg is the TC-Gaming vendor: game launch, and the DES-ECB encryption and sha256 signature its calls use in both
// directions. Its wallet callback is in internal/logic/tcg.
package tcg

import (
	"bytes"
	"context"
	"crypto/des"
	"crypto/md5"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "TCG"

// Config is t_vendor_config.settings for TC-Gaming (same keys as the legacy gateway). Params are DES-ECB/PKCS5 encrypted
// with MerchantDesKey and signed sha256(params + MerchantSignKey).
type Config struct {
	MerchantCode    string `json:"merchant_code"`
	MerchantDesKey  string `json:"merchant_des_key"`  // 8-byte DES key
	MerchantSignKey string `json:"merchant_sign_key"` // sha256 sign key
	BaseAPIURL      string `json:"base_api_url"`      // http://<server>/doBusiness.do
	GameBaseURL     string `json:"game_base_url"`     // prefix for the game_url that lg returns
	Prefix          string `json:"prefix"`            // account prefix (digits and lowercase only)
	Currency        string `json:"currency"`
	// ProductType is the TC-Gaming product code the launch targets. The merchant is entitled to 420 (TCG VN Lottery); one
	// product line per merchant_code is assumed.
	ProductType int `json:"product_type"`
	// LotteryBetMode is the VN lottery flavor lg launches (product type 420 needs it): "Lott" or "Elott".
	LotteryBetMode string `json:"lottery_bet_mode"`
}

func (c *Config) Validate() error { return nil }

// Sign is hex(sha256(params + signKey)).
func Sign(params, signKey string) string {
	sum := sha256.Sum256([]byte(params + signKey))
	return hex.EncodeToString(sum[:])
}

// SignOK compares a received signature in constant time. An empty sign key never matches.
func SignOK(got, params, signKey string) bool {
	return signKey != "" && subtle.ConstantTimeCompare([]byte(Sign(params, signKey)), []byte(got)) == 1
}

// EncryptECB DES-ECB encrypts with PKCS5 padding and returns base64.
func EncryptECB(key, plaintext []byte) (string, error) {
	block, err := des.NewCipher(key)
	if err != nil {
		return "", err
	}
	bs := block.BlockSize()
	padLen := bs - len(plaintext)%bs
	data := append(append([]byte{}, plaintext...), bytes.Repeat([]byte{byte(padLen)}, padLen)...)
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += bs {
		block.Encrypt(out[i:i+bs], data[i:i+bs])
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

// DecryptECB DES-ECB decrypts a base64 ciphertext and strips the PKCS5 padding.
func DecryptECB(key []byte, ciphertextB64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return nil, err
	}
	block, err := des.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(raw) == 0 || len(raw)%bs != 0 {
		return nil, errors.New("des: invalid ciphertext length")
	}
	out := make([]byte, len(raw))
	for i := 0; i < len(raw); i += bs {
		block.Decrypt(out[i:i+bs], raw[i:i+bs])
	}
	padLen := int(out[len(out)-1])
	if padLen <= 0 || padLen > bs {
		return nil, errors.New("des: invalid padding")
	}
	return out[:len(out)-padLen], nil
}

// StripPrefix recovers the internal account from a TCG username: the prefix is a fixed string glued onto the account, since
// TCG usernames have no separators.
func (c Config) StripPrefix(username string) string { return strings.TrimPrefix(username, c.Prefix) }

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg  *vendorcfg.Store
	cur  Currencies
	http call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username  string `json:"username"`
	GameUrl   string `json:"game_url"`
	ExpiresIn int    `json:"expires_in"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// cmReq is the params of method cm (register player).
type cmReq struct {
	Method   string `json:"method"`
	Username string `json:"username"`
	Password string `json:"password"`
	Currency string `json:"currency,omitempty"`
}

// lgReq is the params of method lg (launch game).
type lgReq struct {
	Method         string       `json:"method"`
	Username       string       `json:"username"`
	ProductType    int          `json:"product_type"`
	IpAddress      string       `json:"ip_address,omitempty"`
	Platform       string       `json:"platform"`
	GameMode       string       `json:"game_mode"`
	GameCode       string       `json:"game_code"`
	Language       string       `json:"language,omitempty"`
	LotteryBetMode string       `json:"lottery_bet_mode,omitempty"` // required for product type 420
	View           string       `json:"view,omitempty"`             // required alongside lottery_bet_mode
	Series         []seriesItem `json:"series,omitempty"`           // required when lottery_bet_mode is "Lott"
}

type seriesItem struct {
	GameGroupCode string  `json:"game_group_code"`
	DefaultSeries float64 `json:"default_series"`
}

type doBusinessResp struct {
	Status       int    `json:"status"`
	ErrorDesc    string `json:"error_desc"`
	ErrorMessage string `json:"error_message"`
	GameUrl      string `json:"game_url"`
}

// derivePassword is a deterministic password that fits TCG's cm rule (6-12 chars of 0-9/A-z), so no secret is stored: the
// player never types it and TCG needs it once, at registration.
func derivePassword(username, signKey string) string {
	sum := md5.Sum([]byte(username + signKey))
	return hex.EncodeToString(sum[:])[:12]
}

func mapLanguage(lang string) string {
	if lang == "" {
		return "EN"
	}
	if strings.EqualFold(lang, "zh-CN") || strings.EqualFold(lang, "zh") {
		return "CN"
	}
	return strings.ToUpper(lang)
}

// doBusiness posts a DES-ECB encrypted, sha256-signed request to TCG's single doBusiness.do endpoint and reads the JSON answer.
func (l *Launcher) doBusiness(ctx context.Context, cfg Config, body any) (*doBusinessResp, error) {
	plain, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request failed: %w", err)
	}
	params, err := EncryptECB([]byte(cfg.MerchantDesKey), plain)
	if err != nil {
		return nil, fmt.Errorf("encrypt params failed: %w", err)
	}
	form := url.Values{}
	form.Set("merchant_code", cfg.MerchantCode)
	form.Set("params", params)
	form.Set("sign", Sign(params, cfg.MerchantSignKey))
	_, raw, err := call.Do(ctx, l.http, http.MethodPost, cfg.BaseAPIURL, []byte(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	var resp doBusinessResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("parse response failed: %v, body: %s", err, raw)
	}
	return &resp, nil
}

// Launch registers the player (safe to repeat) and launches the game. The account is "<prefix><user id>" in lowercase.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" {
		return nil, errors.New("tcg: base_api_url not configured")
	}
	if cfg.MerchantCode == "" || cfg.MerchantDesKey == "" || cfg.MerchantSignKey == "" {
		return nil, errors.New("tcg: merchant credentials not configured")
	}
	username := strings.ToLower(cfg.Prefix + p.UserId)
	ccy := currency.Normalize(cfg.Currency)
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("tcg: %w", err)
		}
	}

	cm, err := l.doBusiness(ctx, cfg, cmReq{Method: "cm", Username: username, Password: derivePassword(username, cfg.MerchantSignKey), Currency: ccy})
	if err != nil {
		return nil, fmt.Errorf("tcg: register player request failed: %w", err)
	}
	if cm.Status != 0 {
		return nil, fmt.Errorf("tcg: register player error status=%d desc=%s", cm.Status, cm.ErrorDesc)
	}

	// Only product type 420 is verified to launch, with game_code "lobby" and platform "MOBILE" (the lg call refuses a request
	// without a game_code and 420 has no game list to take one from), so both are fixed.
	mode := cfg.LotteryBetMode
	if mode == "" {
		mode = "Elott"
	}
	lg := lgReq{
		Method: "lg", Username: username, ProductType: cfg.ProductType, Platform: "MOBILE", GameMode: "1", // 1: real-money account
		GameCode: "lobby", Language: mapLanguage(p.Language), LotteryBetMode: mode, View: "lobby",
	}
	if mode == "Lott" {
		lg.Series = []seriesItem{{GameGroupCode: "VIETNAM_LOTTO", DefaultSeries: 97.5}}
	}
	resp, err := l.doBusiness(ctx, cfg, lg)
	if err != nil {
		return nil, fmt.Errorf("tcg: launch game request failed: %w", err)
	}
	if resp.Status != 0 {
		return nil, fmt.Errorf("tcg: launch game error status=%d desc=%s", resp.Status, resp.ErrorDesc)
	}
	if resp.GameUrl == "" {
		return nil, errors.New("tcg: empty game_url in response")
	}
	gameURL := resp.GameUrl
	if !strings.HasPrefix(gameURL, "http") {
		gameURL = strings.TrimRight(cfg.GameBaseURL, "/") + "/" + strings.TrimLeft(gameURL, "/")
	}
	logx.WithContext(ctx).Infof("[login|tcg|u=%s] launch_game success username=%s", p.UserId, username)
	return Rsp{Username: username, GameUrl: gameURL}, nil
}
