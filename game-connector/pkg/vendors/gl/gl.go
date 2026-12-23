// Package gl is the GL (Global Lottery) vendor: game launch and the request token. Its wallet callbacks are in
// internal/logic/gl.
//
// GL posts JSON to one url and picks the operation with "method". Both directions carry the same static token:
// md5 (lower-case hex) of the upper-cased merchant_code + secret_key. There is no per-request signature.
package gl

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "GL"

// FallbackCurrency is used when the player's wallet currency is not known.
const FallbackCurrency = "USD"

// Config is t_vendor_config.settings for GL (same keys as the legacy gateway).
type Config struct {
	MerchantCode string `json:"merchant_code"`
	SecretKey    string `json:"secret_key"`
	BaseAPIURL   string `json:"base_api_url"`
}

func (c *Config) Validate() error {
	if c.MerchantCode == "" || c.SecretKey == "" {
		return errors.New("merchant_code and secret_key are required")
	}
	return nil
}

// Token is md5(strtoupper(merchant_code + secret_key)) as lower-case hex.
func (c Config) Token() string {
	sum := md5.Sum([]byte(strings.ToUpper(c.MerchantCode + c.SecretKey)))
	return hex.EncodeToString(sum[:])
}

// TokenOK compares a callback's token with the expected one, ignoring case, in constant time.
func (c Config) TokenOK(got string) bool {
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(got)), []byte(c.Token())) == 1
}

// password is the account's GL password: md5 of the account and a fixed salt, cut to 16 characters. The player
// never sees it, and it must stay the same as the legacy gateway's so existing GL accounts keep working.
func password(account string) string {
	sum := md5.Sum([]byte(account + "@#a$w%vc!&yc&*"))
	return hex.EncodeToString(sum[:])[:16]
}

type Catalog interface {
	ValidateGame(ctx context.Context, venKey string) error
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	http    call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, http: h}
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
	Status      string `json:"status"`
	Description string `json:"description"`
	Url         string `json:"url"`
	Token       string `json:"token"`
}

func (l *Launcher) post(ctx context.Context, cfg Config, body map[string]string) (reply, error) {
	b, _ := json.Marshal(body)
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.BaseAPIURL, "/")+"/input.php", b, nil)
	if err != nil {
		return reply{}, fmt.Errorf("gl: %s: %w", body["method"], err)
	}
	var r reply
	if err := json.Unmarshal(raw, &r); err != nil {
		return reply{}, fmt.Errorf("gl: parse %s: %w body=%s", body["method"], err, raw)
	}
	return r, nil
}

// withScheme adds https:// to the bare domain GL answers with.
func withScheme(u string) string {
	if u == "" || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	return "https://" + u
}

const (
	statusLaunched = "Success"
	descCreated    = "SUCCESS"
	descExists     = "DUPLICATE_PLAYER"
)

// Launch makes sure the player exists on GL (a duplicate is fine) and asks for the game url.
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
	if cfg.BaseAPIURL == "" {
		return nil, errors.New("gl: base_api_url not configured")
	}
	account := p.Username
	if account == "" {
		account = "user" + p.UserId
	}
	token, pwd := cfg.Token(), password(account)

	r, err := l.post(ctx, cfg, map[string]string{"method": "apiCreateMember", "username": account, "password": pwd, "country": "MY", "token": token})
	if err != nil {
		return nil, err
	}
	if r.Description != descCreated && r.Description != descExists {
		return nil, fmt.Errorf("gl: apiCreateMember status=%s desc=%s", r.Status, r.Description)
	}

	in := map[string]string{"method": "apiLaunchGame", "username": account, "token": token, "password": pwd, "lang": "en"}
	if p.BackUrl != "" {
		in["returnURL"] = p.BackUrl
	}
	if p.GameVenKey != "" {
		in["game"] = p.GameVenKey
	}
	r, err = l.post(ctx, cfg, in)
	if err != nil {
		return nil, err
	}
	if r.Status != statusLaunched {
		return nil, fmt.Errorf("gl: apiLaunchGame status=%s desc=%s", r.Status, r.Description)
	}
	if r.Url == "" {
		return nil, errors.New("gl: empty game url")
	}
	logx.WithContext(ctx).Infof("[login|gl|u=%s] login ok", account)
	return Rsp{Username: account, GameUrl: withScheme(r.Url), Token: r.Token}, nil
}
