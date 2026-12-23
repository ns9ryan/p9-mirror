// Package zhifeng is the Zhifeng (OneAPI game aggregator) vendor: game launch and request signing. Its wallet and
// sports callbacks are in internal/logic/zhifeng.
//
// Both directions are JSON signed with the X-Signature header: hex HMAC-SHA256 of the JSON body, keyed with
// x_api_secret. Our own calls also carry the X-API-Key header.
package zhifeng

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "ZHIFENG"

// HostKey is the host the shared /wallet/* paths are told apart by ("zhifeng.vendor.prod" -> "zhifeng.vendor").
const HostKey = "zhifeng.vendor"

// Currency is the only currency Zhifeng's callbacks may name.
const Currency = "USD"

// AdjustmentGame is the game sports adjustments are booked under (they name none).
const AdjustmentGame = "PGS_100"

// Config is t_vendor_config.settings for Zhifeng (same keys as the legacy gateway).
type Config struct {
	ApiURL    string `json:"api_url"`
	ApiKey    string `json:"x_api_key"`
	ApiSecret string `json:"x_api_secret"`
	BackURL   string `json:"back_url"`
}

func (c *Config) Validate() error {
	if c.ApiSecret == "" {
		return errors.New("x_api_secret is required")
	}
	return nil
}

// Sign is the X-Signature of a body: lower-case hex HMAC-SHA256 keyed with the secret.
func Sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// SignatureOK compares a received X-Signature with the one expected for body, in constant time. Zhifeng may wrap
// the header value in double quotes; they are dropped.
func SignatureOK(body []byte, secret, got string) bool {
	got = strings.Trim(got, `"`)
	return secret != "" && got != "" && subtle.ConstantTimeCompare([]byte(Sign(body, secret)), []byte(got)) == 1
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
	Device(ctx context.Context, venCode, device, fallback string) string
	ValidateGame(ctx context.Context, venKey string) error
}

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	cur     Currencies
	http    call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
	Token    string `json:"token,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return r.Token }

// gameURLReq is the body of POST /game/url. The field order is the order Zhifeng's signature is taken over.
type gameURLReq struct {
	Username  string `json:"username"`
	TraceID   string `json:"traceId"`
	GameCode  string `json:"gameCode"`
	Language  string `json:"language"`
	Platform  string `json:"platform"`
	Currency  string `json:"currency"`
	LobbyURL  string `json:"lobbyUrl"`
	IPAddress string `json:"ipAddress"`
}

func uuid4() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

// deviceMapCode is the vendor code the legacy gateway looked the device mapping up under. It is DBLive's, not
// Zhifeng's (a legacy slip); kept so a launch names the same platform as before.
const deviceMapCode = "DBLIVE"

// Launch asks Zhifeng for the game url. There is no separate sign-up: Zhifeng creates the player on first use.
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
	if cfg.ApiURL == "" {
		return nil, errors.New("zhifeng: api_url not configured")
	}
	ccy := currency.Normalize(Currency)
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("zhifeng: %w", err)
		}
	}
	trace, err := uuid4()
	if err != nil {
		return nil, err
	}
	body, _ := json.Marshal(gameURLReq{
		Username: p.Username, TraceID: trace, GameCode: p.GameVenKey,
		Language: l.catalog.Lang(ctx, Code, p.Language, "en"),
		Platform: l.catalog.Device(ctx, deviceMapCode, strconv.Itoa(p.DeviceType), "H5"),
		Currency: ccy, LobbyURL: p.BackUrl, IPAddress: p.Ip,
	})
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.ApiURL, "/")+"/game/url", body,
		map[string]string{"X-API-Key": cfg.ApiKey, "X-Signature": Sign(body, cfg.ApiSecret)})
	if err != nil {
		return nil, fmt.Errorf("zhifeng: game url: %w", err)
	}
	var r struct {
		Status string `json:"status"`
		Data   struct {
			GameURL string `json:"gameUrl"`
			Token   string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("zhifeng: parse game url: %w body=%s", err, raw)
	}
	if r.Status != "SC_OK" {
		return nil, fmt.Errorf("zhifeng: game url status=%s", r.Status)
	}
	if r.Data.GameURL == "" {
		return nil, errors.New("zhifeng: empty game url")
	}
	logx.WithContext(ctx).Infof("[login|zhifeng|u=%s] login ok", p.Username)
	return Rsp{Username: p.Username, GameUrl: r.Data.GameURL}, nil
}
