// Package dblive is the DBLive (OB live casino) vendor: game launch, request signing and the player naming rules.
// Its wallet callbacks are in internal/logic/dblive.
//
// Callbacks are signed with md5 over the params string plus wallet_md5_key (upper-case hex). Our own calls to
// DBLive send the params AES/ECB/PKCS5 encrypted and base64 encoded, signed with md5_key.
package dblive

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
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "DBLIVE"

// GameKey is the game the activity, tip and rebate money is booked under (it has to exist in t_game for DBLive).
const GameKey = "dblive"

// FallbackCurrency is used when the player's wallet currency is not known.
const FallbackCurrency = "USD"

// Config is t_vendor_config.settings for DBLive (same keys as the legacy gateway).
type Config struct {
	MerchantCode string `json:"merchant_code"`
	SecretKey    string `json:"secret_key"`
	ApiURL       string `json:"api_url"`
	DataURL      string `json:"data_url"`
	Md5Key       string `json:"md5_key"`        // signs our calls to DBLive
	AesKey       string `json:"aes_key"`        // encrypts the params of our calls
	WalletMd5Key string `json:"wallet_md5_key"` // signs DBLive's callbacks and our answers
	BackURL      string `json:"back_url"`
}

func (c *Config) Validate() error {
	if c.MerchantCode == "" || c.WalletMd5Key == "" {
		return errors.New("merchant_code and wallet_md5_key are required")
	}
	return nil
}

// Prefix is what DBLive puts before every player name: the merchant code in lower case.
func (c Config) Prefix() string { return strings.ToLower(c.MerchantCode) }

// RemovePrefix turns DBLive's player name into the platform account name.
func (c Config) RemovePrefix(loginName string) string {
	return strings.TrimPrefix(loginName, c.Prefix())
}

func md5Upper(s string) string {
	sum := md5.Sum([]byte(s))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// CallbackSign is the signature of a callback's params string (and of our answer's data string).
func (c Config) CallbackSign(s string) string { return md5Upper(s + c.WalletMd5Key) }

// SignatureOK compares a callback's signature with the one expected for its params, in constant time.
func (c Config) SignatureOK(params, got string) bool {
	return subtle.ConstantTimeCompare([]byte(c.CallbackSign(params)), []byte(strings.ToUpper(got))) == 1
}

// aesECBBase64 encrypts plain with AES/ECB/PKCS5Padding and base64 encodes it, as DBLive's API wants.
func aesECBBase64(plain, key string) (string, error) {
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}
	bs := block.BlockSize()
	pad := bs - len(plain)%bs
	buf := append([]byte(plain), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(buf))
	for i := 0; i < len(buf); i += bs {
		block.Encrypt(out[i:i+bs], buf[i:i+bs])
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

// password is the account's DBLive password: md5 of the account and a fixed salt, cut to 16 characters. The
// player never sees it, and it must stay the same as the legacy gateway's.
func password(account string) string {
	sum := md5.Sum([]byte(account + "@#a$w%vc!&yc&*"))
	return hex.EncodeToString(sum[:])[:16]
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
	ValidateGame(ctx context.Context, venKey string) error
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	http    call.HTTPDoer
	now     func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, http: h, now: time.Now}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
	Token    string `json:"token,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return r.Token }

type reply struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
}

// post sends params the way DBLive wants them: encrypted, with the signature of the plain text beside them.
func (l *Launcher) post(ctx context.Context, cfg Config, path string, params map[string]any) (reply, error) {
	plain, _ := json.Marshal(params)
	enc, err := aesECBBase64(string(plain), cfg.AesKey)
	if err != nil {
		return reply{}, fmt.Errorf("dblive: encrypt: %w", err)
	}
	body, _ := json.Marshal(map[string]string{"merchantCode": cfg.MerchantCode, "signature": md5Upper(string(plain) + cfg.Md5Key), "params": enc})
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.ApiURL, "/")+path, body, nil)
	if err != nil {
		return reply{}, fmt.Errorf("dblive: %s: %w", path, err)
	}
	var r reply
	if err := json.Unmarshal(raw, &r); err != nil {
		return reply{}, fmt.Errorf("dblive: parse %s: %w body=%s", path, err, raw)
	}
	return r, nil
}

// Launch makes sure the player exists on DBLive and asks for the game url. game_ven_key is the game type id (0 for
// the lobby).
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	if p.GameVenKey != "" {
		if err := l.catalog.ValidateGame(ctx, p.GameVenKey); err != nil {
			return nil, err
		}
	}
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.ApiURL == "" || cfg.AesKey == "" || cfg.Md5Key == "" {
		return nil, errors.New("dblive: api_url, aes_key and md5_key must be configured")
	}
	account := p.Username
	if account == "" {
		account = "user" + p.UserId
	}
	loginName, pwd := cfg.MerchantCode+account, password(account)

	// 200 created, 20000 already there
	r, err := l.post(ctx, cfg, "/api/merchant/create/v2", map[string]any{
		"loginName": loginName, "loginPassword": pwd, "lang": 1, "timestamp": l.now().UnixMilli()})
	if err != nil {
		return nil, err
	}
	if r.Code != "200" && r.Code != "20000" {
		return nil, fmt.Errorf("dblive: create member code=%s msg=%s", r.Code, r.Message)
	}

	lang, _ := strconv.Atoi(l.catalog.Lang(ctx, Code, p.Language, "1"))
	in := map[string]any{"loginName": loginName, "loginPassword": pwd, "deviceType": p.DeviceType, "lang": lang,
		"backurl": p.BackUrl, "timestamp": l.now().UnixMilli()}
	if p.Ip != "" {
		in["ip"] = p.Ip
	}
	if gameType, err := strconv.Atoi(p.GameVenKey); err == nil && gameType != 0 {
		in["gameTypeId"] = gameType
	}
	r, err = l.post(ctx, cfg, "/api/merchant/forwardGame/v2", in)
	if err != nil {
		return nil, err
	}
	if r.Code != "200" {
		return nil, fmt.Errorf("dblive: forward game code=%s msg=%s", r.Code, r.Message)
	}
	url, _ := r.Data["url"].(string)
	if url == "" {
		return nil, errors.New("dblive: url not found in the response data")
	}
	logx.WithContext(ctx).Infof("[login|dblive|u=%s] login ok", account)
	return Rsp{Username: account, GameUrl: url}, nil
}
