// Package sagaming is the SA Gaming vendor: game launch and the DES-CBC encryption and MD5 signature its calls use. Its wallet
// pushes are in internal/logic/sagaming.
package sagaming

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/des"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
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

const Code = "SAGAMING"

// Config is t_vendor_config.settings for SA Gaming (same keys as the legacy gateway).
type Config struct {
	SecretKey  string `json:"secret_key"`   // the "Key" of the outbound web service calls
	EncryptKey string `json:"encrypt_key"`  // the 8-byte DES key, for both directions
	MD5Key     string `json:"md5_key"`      // the MD5 sign key of the outbound calls
	BaseAPIURL string `json:"base_api_url"` // the API host, for example http://<api-url>
	Lobby      string `json:"lobby"`        // the lobby code added to the launch url
}

func (c *Config) Validate() error { return nil }

// controlPadCutset is the set of trailing padding bytes SA Gaming's own reference decrypt (PHP: rtrim($str, "\x01..\x1F"))
// strips. It is mirrored on decrypt, so any padding scheme the sender used is tolerated.
const controlPadCutset = "\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d\x0e\x0f" +
	"\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f"

// Encrypt is DES-CBC with iv = key and PKCS7 padding, as base64: SA Gaming's web service (section 4) and seamless wallet
// (section 6.3) both fix the iv to the key.
func Encrypt(key []byte, plaintext string) (string, error) {
	block, err := des.NewCipher(key)
	if err != nil {
		return "", err
	}
	padLen := block.BlockSize() - len(plaintext)%block.BlockSize()
	data := append([]byte(plaintext), bytes.Repeat([]byte{byte(padLen)}, padLen)...)
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, key).CryptBlocks(out, data)
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt DES-CBC decrypts a base64 ciphertext (iv = key) and strips the trailing padding bytes.
func Decrypt(key []byte, ciphertextB64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return "", err
	}
	block, err := des.NewCipher(key)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 || len(raw)%block.BlockSize() != 0 {
		return "", errors.New("des: invalid ciphertext length")
	}
	out := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, key).CryptBlocks(out, raw)
	return string(bytes.TrimRight(out, controlPadCutset)), nil
}

// MD5 is the lower-case hex MD5 of s.
func MD5(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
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
	Username  string `json:"username"`
	GameUrl   string `json:"game_url"`
	ExpiresIn int    `json:"expires_in"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// loginRequestPath is added to the API host: "<api-url>/api/api.aspx" (section 4.3).
const loginRequestPath = "/api/api.aspx"

type loginRequestResponse struct {
	XMLName          xml.Name `xml:"LoginRequestResponse"`
	Token            string   `xml:"Token"`
	DisplayName      string   `xml:"DisplayName"`
	GameLaunchDomain string   `xml:"GameLaunchDomain"`
	GameLaunchURL    string   `xml:"GameLaunchURL"`
	ErrorMsgId       int      `xml:"ErrorMsgId"`
	ErrorMsg         string   `xml:"ErrorMsg"`
}

// Launch calls SA Gaming's LoginRequest web service (section 5.2.1), which creates the username when it does not exist yet,
// and returns the launch url. game_ven_key is the default table.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" || len(cfg.EncryptKey) != 8 || cfg.SecretKey == "" || cfg.MD5Key == "" {
		return nil, errors.New("sagaming: base_api_url / encrypt_key(8 bytes) / secret_key / md5_key not configured")
	}
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("sagaming: %w", err)
		}
	}
	id, _ := strconv.ParseInt(strings.TrimSpace(p.UserId), 10, 64)
	username := "user" + strconv.FormatInt(id, 10)
	timestamp := l.now().Format("20060102150405")
	qs := fmt.Sprintf("method=LoginRequest&Key=%s&Time=%s&Username=%s&CurrencyType=%s", cfg.SecretKey, timestamp, username, ccy)
	encrypted, err := Encrypt([]byte(cfg.EncryptKey), qs)
	if err != nil {
		return nil, fmt.Errorf("sagaming: encrypt request failed: %w", err)
	}
	sign := MD5(qs + cfg.MD5Key + timestamp + cfg.SecretKey)
	body := url.Values{"q": {encrypted}, "s": {sign}}.Encode()
	apiURL := strings.TrimRight(cfg.BaseAPIURL, "/") + loginRequestPath
	logx.WithContext(ctx).Infof("[login|sagaming|u=%s] LoginRequest %s", username, apiURL)
	_, raw, err := call.Do(ctx, l.http, http.MethodPost, apiURL, []byte(body), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return nil, fmt.Errorf("sagaming: LoginRequest failed: %w", err)
	}
	var resp loginRequestResponse
	if err := xml.Unmarshal(raw, &resp); err != nil {
		logx.WithContext(ctx).Errorf("[login|sagaming|u=%s] unmarshal LoginRequest response failed: %v, body: %s", username, err, raw)
		return nil, fmt.Errorf("sagaming: parse response failed: %w", err)
	}
	if resp.ErrorMsgId != 0 {
		return nil, fmt.Errorf("sagaming: vendor error code=%d message=%s", resp.ErrorMsgId, resp.ErrorMsg)
	}
	if resp.GameLaunchURL == "" {
		return nil, errors.New("sagaming: empty GameLaunchURL in response")
	}
	return Rsp{Username: username, GameUrl: launchParams(resp.GameLaunchURL, cfg.Lobby, p)}, nil
}

// launchParams adds the optional launch parameters to SA's GameLaunchURL (section 8.1).
func launchParams(launchURL, lobby string, p launch.Param) string {
	u, err := url.Parse(launchURL)
	if err != nil {
		return launchURL
	}
	q := u.Query()
	if lobby != "" && q.Get("lobby") == "" {
		q.Set("lobby", lobby)
	}
	lang := p.Language
	if lang == "" {
		lang = "en-us"
	}
	q.Set("lang", lang)
	if p.DeviceType >= 2 {
		q.Set("mobile", "true")
	}
	if p.BackUrl != "" {
		q.Set("returnurl", p.BackUrl)
	}
	u.RawQuery = q.Encode()
	result := strings.ReplaceAll(u.String(), "%40", "@")
	if p.GameVenKey != "" {
		result += "&options=defaulttable=" + p.GameVenKey
	}
	return result
}
