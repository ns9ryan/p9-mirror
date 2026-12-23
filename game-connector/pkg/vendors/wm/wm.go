// Package wm is the WM (Casino) vendor: game launch. Its wallet callbacks are in internal/logic/wm.
//
// WM talks form-encoded POSTs to one URL and picks the operation with a "cmd" field, in both directions.
// Every call carries the same static "signature" the operator agreed with WM; there is no per-request
// signing.
package wm

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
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
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "WM"

// Config is t_vendor_config.settings for WM.
type Config struct {
	BaseAPIURL string `json:"base_api_url"` // e.g. http://api.a45.me/api/wallet/Gateway.php
	VendorId   string `json:"vendor_id"`    // outbound only: WM's inbound calls do not carry it
	Signature  string `json:"signature"`
	Currency   string `json:"currency"`
}

func (c *Config) Validate() error {
	if c.Signature == "" {
		return errors.New("signature is required")
	}
	return nil
}

func LoadConfig(ctx context.Context, s *vendorcfg.Store) (Config, error) {
	return vendorcfg.Load[Config](ctx, s, Code)
}

// SignatureOK compares the static secret in constant time. An empty secret never matches.
func SignatureOK(got, secret string) bool {
	return secret != "" && subtle.ConstantTimeCompare([]byte(got), []byte(secret)) == 1
}

// lang maps our language codes to WM's numeric ones.
var lang = map[string]int{
	"zh-cn": 0, "zh": 0, "en": 1, "th": 2, "vi": 3, "ja": 4, "ko": 5, "hi": 6, "ms": 7, "id": 8, "zh-tw": 9, "es": 10, "ru": 11,
}

func langCode(l string) int {
	if v, ok := lang[strings.ToLower(l)]; ok {
		return v
	}
	return 1
}

// password is the md5 of the account: WM needs one, the player never sees it.
func password(user string) string {
	s := md5.Sum([]byte(user))
	return hex.EncodeToString(s[:])
}

type Catalog interface {
	GameCat(ctx context.Context, venKey, parentVenCode string) (int64, error)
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
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type reply struct {
	ErrorCode    int    `json:"errorCode"`
	ErrorMessage string `json:"errorMessage"`
	Result       string `json:"result"`
}

func (l *Launcher) post(ctx context.Context, cfg Config, form url.Values) (reply, error) {
	_, raw, err := call.Do(ctx, l.http, "POST", cfg.BaseAPIURL, []byte(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return reply{}, fmt.Errorf("wm: gateway request failed: %w", err)
	}
	var r reply
	if err := json.Unmarshal(raw, &r); err != nil {
		return reply{}, fmt.Errorf("wm: parse gateway response failed: %w (body=%s)", err, raw)
	}
	return r, nil
}

// register makes sure the player exists on WM. errorCode 104 (account already used) counts as success, so it
// is safe on every launch.
func (l *Launcher) register(ctx context.Context, cfg Config, user string) error {
	id, _ := strconv.ParseInt(user, 10, 64)
	r, err := l.post(ctx, cfg, url.Values{
		"cmd": {"MemberRegister"}, "vendorId": {cfg.VendorId}, "signature": {cfg.Signature}, "user": {user},
		"password": {password(user)}, "username": {"user" + strconv.FormatInt(id, 10)}, "timestamp": {strconv.FormatInt(l.now().Unix(), 10)},
	})
	if err != nil {
		return err
	}
	if r.ErrorCode != 0 && r.ErrorCode != 104 {
		return fmt.Errorf("wm: MemberRegister failed errorCode=%d msg=%s", r.ErrorCode, r.ErrorMessage)
	}
	return nil
}

func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	cfg, err := LoadConfig(ctx, l.cfg)
	if err != nil || cfg.BaseAPIURL == "" || cfg.VendorId == "" || cfg.Signature == "" {
		return nil, errors.New("wm: vendor not configured")
	}
	p := req.Param
	user := p.UserId
	if user == "" {
		return nil, errors.New("wm: user_id is required")
	}
	if err := l.register(ctx, cfg, user); err != nil {
		return nil, err
	}
	form := url.Values{
		"cmd": {"LoginGame"}, "vendorId": {cfg.VendorId}, "signature": {cfg.Signature}, "user": {user},
		"password": {password(user)}, "lang": {strconv.Itoa(langCode(p.Language))}, "timestamp": {strconv.FormatInt(l.now().Unix(), 10)},
	}
	if p.BackUrl != "" {
		form.Set("returnurl", p.BackUrl)
	}
	// Category 3 games launch straight into WM's electronic-game (slot) mode.
	switch cat, err := l.catalog.GameCat(ctx, p.GameVenKey, Code); {
	case err != nil:
		logx.WithContext(ctx).Infof("wm: game %s not resolved, launching in default mode: %v", p.GameVenKey, err)
	case cat == 3:
		form.Set("slot", "1")
		form.Set("slotCode", "5031")
		form.Set("slotGameId", p.GameVenKey)
	}
	r, err := l.post(ctx, cfg, form)
	if err != nil {
		return nil, err
	}
	if r.ErrorCode != 0 {
		return nil, fmt.Errorf("wm: LoginGame failed errorCode=%d msg=%s", r.ErrorCode, r.ErrorMessage)
	}
	if r.Result == "" {
		return nil, errors.New("wm: empty game url returned")
	}
	return Rsp{Username: user, GameUrl: r.Result}, nil
}
