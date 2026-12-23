// Package v8poker is the V8 Poker vendor: game launch, and the request signature and encryption its calls use in both
// directions:
//
//	key   = MD5(agent + timestamp + md5_key), lower-case hex
//	param = Base64(AES/ECB/PKCS5Padding(plain query string, des_key))
//
// (the doc calls the AES key "DESKey"). Its wallet callback is in internal/logic/v8poker.
package v8poker

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/md5"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "V8POKER"

// Config is t_vendor_config.settings for V8 Poker (same keys as the legacy gateway).
type Config struct {
	Agent        string `json:"agent"`          // agent id
	MD5Key       string `json:"md5_key"`        // key of the MD5 check
	DESKey       string `json:"des_key"`        // the AES key
	BaseAPIURL   string `json:"base_api_url"`   // the channelHandle endpoint
	RecordAPIURL string `json:"record_api_url"` // the getRecordHandle endpoint
	LineCode     string `json:"line_code"`      // site id (10 characters at most)
}

func (c *Config) Validate() error { return nil }

// BuildKey is MD5(agent + timestamp + md5Key) as lower-case hex.
func BuildKey(agent, timestamp, md5Key string) string {
	sum := md5.Sum([]byte(agent + timestamp + md5Key))
	return hex.EncodeToString(sum[:])
}

// VerifyKey compares an inbound key with the expected one, ignoring case. An empty md5 key never matches.
func VerifyKey(agent, timestamp, md5Key, inbound string) bool {
	return md5Key != "" && subtle.ConstantTimeCompare([]byte(BuildKey(agent, timestamp, md5Key)), []byte(strings.ToLower(inbound))) == 1
}

func pkcs5Pad(src []byte, blockSize int) []byte {
	pad := blockSize - len(src)%blockSize
	return append(src, bytes.Repeat([]byte{byte(pad)}, pad)...)
}

func pkcs5Unpad(src []byte) ([]byte, error) {
	if len(src) == 0 {
		return nil, errors.New("v8poker pkcs5: empty input")
	}
	pad := int(src[len(src)-1])
	if pad == 0 || pad > len(src) {
		return nil, errors.New("v8poker pkcs5: invalid padding")
	}
	for i := len(src) - pad; i < len(src); i++ {
		if src[i] != byte(pad) {
			return nil, errors.New("v8poker pkcs5: bad padding byte")
		}
	}
	return src[:len(src)-pad], nil
}

// EncryptParam AES-ECB-PKCS5 encrypts plain and returns standard Base64.
func EncryptParam(plain, desKey string) (string, error) {
	block, err := aes.NewCipher([]byte(desKey))
	if err != nil {
		return "", fmt.Errorf("v8poker aes cipher: %w", err)
	}
	bs := block.BlockSize()
	padded := pkcs5Pad([]byte(plain), bs)
	out := make([]byte, len(padded))
	for i := 0; i < len(padded); i += bs {
		block.Encrypt(out[i:i+bs], padded[i:i+bs])
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

// DecryptParam Base64-decodes then AES-ECB-PKCS5 decrypts the ciphertext.
func DecryptParam(cipherB64, desKey string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(cipherB64)
	if err != nil {
		// a "+" that arrived as a space in a query string
		raw, err = base64.StdEncoding.DecodeString(strings.ReplaceAll(cipherB64, " ", "+"))
		if err != nil {
			return "", fmt.Errorf("v8poker base64 decode: %w", err)
		}
	}
	block, err := aes.NewCipher([]byte(desKey))
	if err != nil {
		return "", fmt.Errorf("v8poker aes cipher: %w", err)
	}
	bs := block.BlockSize()
	if len(raw) == 0 || len(raw)%bs != 0 {
		return "", fmt.Errorf("v8poker ciphertext length %d not multiple of block size %d", len(raw), bs)
	}
	out := make([]byte, len(raw))
	for i := 0; i < len(raw); i += bs {
		block.Decrypt(out[i:i+bs], raw[i:i+bs])
	}
	plain, err := pkcs5Unpad(out)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// ParseParamMap parses a decrypted query string such as "s=1001&account=user1&currency=CNY".
func ParseParamMap(plain string) (map[string]string, error) {
	values, err := url.ParseQuery(plain)
	if err != nil {
		return nil, fmt.Errorf("v8poker parse param: %w", err)
	}
	out := make(map[string]string, len(values))
	for k, vs := range values {
		if len(vs) > 0 {
			out[k] = vs[0]
		}
	}
	return out, nil
}

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg  *vendorcfg.Store
	cur  Currencies
	http call.HTTPDoer
	now  func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, http: h, now: time.Now}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch calls V8's S0 channelHandle (s=0, money=0) and returns the game url. game_ven_key is the KindID (0, the lobby, when
// there is none).
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" {
		return nil, errors.New("v8poker: base_api_url not configured")
	}
	if cfg.Agent == "" || cfg.MD5Key == "" || cfg.DESKey == "" {
		return nil, errors.New("v8poker: agent / md5_key / des_key not configured")
	}
	account := p.Username
	if account == "" {
		account = "user" + p.UserId
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("v8poker: %w", err)
		}
	}
	kindID := p.GameVenKey
	if kindID == "" && p.GameId != 0 {
		kindID = strconv.FormatInt(p.GameId, 10)
	}
	if kindID == "" {
		kindID = "0" // lobby
	}
	lineCode := cfg.LineCode
	if lineCode == "" {
		lineCode = "ns9"
	}
	ip := p.Ip
	if ip == "" {
		ip = "127.0.0.1"
	}
	now := l.now()
	orderID := cfg.Agent + now.Format("20060102150405") + fmt.Sprintf("%03d", now.Nanosecond()/1e6) + account
	plain := fmt.Sprintf("s=0&account=%s&money=0&orderid=%s&ip=%s&lineCode=%s&KindID=%s&currency=%s", account, orderID, ip, lineCode, kindID, ccy)
	paramEnc, err := EncryptParam(plain, cfg.DESKey)
	if err != nil {
		return nil, fmt.Errorf("v8poker: encrypt param: %w", err)
	}
	timestamp := strconv.FormatInt(now.UnixMilli(), 10)
	// base_api_url is the full S0 endpoint (nothing is appended to it)
	apiURL := strings.TrimRight(cfg.BaseAPIURL, "/") + "?" + url.Values{
		"agent": {cfg.Agent}, "timestamp": {timestamp}, "param": {paramEnc}, "key": {BuildKey(cfg.Agent, timestamp, cfg.MD5Key)},
	}.Encode()
	logx.WithContext(ctx).Infof("[login|v8poker|u=%s] S0 login request plain=%s", account, plain)
	_, raw, err := call.Do(ctx, l.http, http.MethodGet, apiURL, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("v8poker: S0 request failed: %w", err)
	}
	var resp struct {
		D struct {
			Code int    `json:"code"`
			URL  string `json:"url"`
		} `json:"d"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		logx.WithContext(ctx).Errorf("[login|v8poker|u=%s] unmarshal S0 response failed: %v body=%s", account, err, raw)
		return nil, fmt.Errorf("v8poker: parse S0 response: %w", err)
	}
	if resp.D.Code != 0 {
		return nil, fmt.Errorf("v8poker: S0 vendor error code=%d body=%s", resp.D.Code, raw)
	}
	if resp.D.URL == "" {
		return nil, errors.New("v8poker: empty game url in S0 response")
	}
	gameURL := resp.D.URL
	if p.BackUrl != "" {
		sep := "?"
		if strings.Contains(gameURL, "?") {
			sep = "&"
		}
		gameURL += sep + "jumpType=3&backUrl=" + url.QueryEscape(p.BackUrl)
	}
	return Rsp{Username: account, GameUrl: gameURL}, nil
}
