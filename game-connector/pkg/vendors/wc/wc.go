// Package wc is the WHITECLIFF vendor: game launch and the mapping from its user ids to our accounts. Its wallet callbacks are
// in internal/logic/wc.
package wc

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "WHITECLIFF"

// Config is t_vendor_config.settings for WHITECLIFF (same keys as the legacy gateway).
type Config struct {
	BaseAPIURL      string `json:"base_api_url"`
	IntegratorCode  string `json:"integrator_code"`  // ag-code header
	IntegratorToken string `json:"integrator_token"` // ag-token header
	SecretKey       string `json:"secret_key"`       // checked against the secret-key header of a callback
}

func (c *Config) Validate() error { return nil }

// SecretOK compares the secret-key header of a callback in constant time. An empty secret never matches.
func (c Config) SecretOK(header string) bool {
	return c.SecretKey != "" && hmac.Equal([]byte(header), []byte(c.SecretKey))
}

// ---- user mapping ---------------------------------------------------------------------------------

type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
}

const userTTL = 30 * 24 * time.Hour

// Users maps the user id WHITECLIFF assigned to our account name, under the legacy key. Callbacks echo the vendor's id; the
// mapping is saved at launch.
type Users struct{ kv KV }

func NewUsers(kv KV) *Users { return &Users{kv: kv} }

func userKey(vendorUserID string) string { return "vendor_user:" + Code + ":" + vendorUserID }

func (u *Users) Save(ctx context.Context, vendorUserID int64, account string) error {
	return u.kv.Set(ctx, userKey(strconv.FormatInt(vendorUserID, 10)), account, userTTL)
}

// LoginName is the account of a WHITECLIFF user id: the mapping saved at launch, else "user<id>" (a session with no saved
// mapping).
func (u *Users) LoginName(ctx context.Context, userID int64) string {
	if name, ok, err := u.kv.Get(ctx, userKey(strconv.FormatInt(userID, 10))); err == nil && ok && name != "" {
		return name
	}
	return "user" + strconv.FormatInt(userID, 10)
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	ValidateGame(ctx context.Context, venKey string) error
	GameInfo(ctx context.Context, venKey, parentVenCode string) (cat int64, venGameID string, err error)
}

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Balancer interface {
	Balance(ctx context.Context, username, ccy string) (*walletflow.Balance, error)
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	cur     Currencies
	bal     Balancer
	users   *Users
	http    call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, b Balancer, u *Users, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, bal: b, users: u, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
	Sid      string `json:"sid"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type authUser struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Balance  float64 `json:"balance"`
	Language string  `json:"language"`
	Currency string  `json:"currency"`
	Sid      string  `json:"sid,omitempty"`
	HomeURL  string  `json:"home_url,omitempty"`
}

type authPrd struct {
	ID       int    `json:"id"`
	Type     int    `json:"type"`
	IsMobile bool   `json:"is_mobile"`
	TableID  string `json:"table_id,omitempty"`
	Category string `json:"category,omitempty"`
}

type authReq struct {
	User authUser `json:"user"`
	Prd  authPrd  `json:"prd"`
}

// Launch calls WHITECLIFF's POST /auth and returns the launch url. game_ven_key is "x-yyy": x is the product id (prd.id), yyy
// its type (prd.type).
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" {
		return nil, errors.New("wc: base_api_url not configured")
	}
	if cfg.IntegratorCode == "" || cfg.IntegratorToken == "" {
		return nil, errors.New("wc: integrator_code / integrator_token not configured")
	}
	userID, _ := strconv.ParseInt(strings.TrimSpace(p.UserId), 10, 64)
	userName := "user" + strconv.FormatInt(userID, 10)
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("wc: %w", err)
		}
	}
	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	// the current balance goes into the /auth request
	bal, err := l.bal.Balance(ctx, userName, ccy)
	if err != nil {
		return nil, fmt.Errorf("wc: get balance failed: %w", err)
	}
	prdIDText, prdTypeText, ok := strings.Cut(p.GameVenKey, "-")
	if !ok {
		return nil, fmt.Errorf("wc: invalid game_ven_key %q, want x-yyy", p.GameVenKey)
	}
	// the game's category decides prd.type and prd.table_id
	if err := l.catalog.ValidateGame(ctx, p.GameVenKey); err != nil {
		return nil, fmt.Errorf("wc: %w", err)
	}
	cat, venGameID, err := l.catalog.GameInfo(ctx, p.GameVenKey, "")
	if err != nil {
		return nil, fmt.Errorf("wc: %w", err)
	}
	prdID, _ := strconv.ParseInt(prdIDText, 10, 64)
	prd := authPrd{ID: int(prdID), IsMobile: p.DeviceType >= 2}
	// Slots and mini games (category 3 / 10) carry the parsed product type (required by WHITECLIFF). Other categories (live
	// tables) have type 0 and the vendor's game id as table_id; table_id is optional and some providers (Dream, Sexy, Pretty
	// Gaming) do not support it, so an empty one is fine.
	if cat == 3 || cat == 10 {
		t, _ := strconv.ParseInt(prdTypeText, 10, 64)
		prd.Type = int(t)
	} else if venGameID != "" && venGameID != "0" {
		prd.TableID = venGameID
	}
	body, err := json.Marshal(authReq{
		User: authUser{ID: userID, Name: userName, Balance: bal.Yuan, Language: lang, Currency: "TET", HomeURL: p.BackUrl},
		Prd:  prd,
	})
	if err != nil {
		return nil, fmt.Errorf("wc: marshal request failed: %w", err)
	}
	apiURL := strings.TrimRight(cfg.BaseAPIURL, "/") + "/auth"
	_, raw, err := call.PostJSON(ctx, l.http, apiURL, body, map[string]string{"ag-code": cfg.IntegratorCode, "ag-token": cfg.IntegratorToken})
	if err != nil {
		return nil, fmt.Errorf("wc: auth request failed: %w", err)
	}
	logx.WithContext(ctx).Infof("[login|wc|u=%s] auth response body=%s", userName, raw)
	var resp struct {
		Status    int    `json:"status"`
		UserID    int64  `json:"user_id"`
		LaunchURL string `json:"launch_url"`
		Sid       string `json:"sid"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		logx.WithContext(ctx).Errorf("[login|wc|u=%s] unmarshal auth response failed: %v, body: %s", userName, err, raw)
		return nil, fmt.Errorf("wc: parse response failed: %w", err)
	}
	if resp.Status != 1 {
		return nil, fmt.Errorf("wc: vendor error code=%s", resp.Error)
	}
	if resp.LaunchURL == "" {
		return nil, errors.New("wc: empty launch_url in response")
	}
	// the user id the vendor assigned maps to our account, so callbacks (which echo it) can be mapped back
	if resp.UserID != 0 {
		if err := l.users.Save(ctx, resp.UserID, userName); err != nil {
			logx.WithContext(ctx).Errorf("[login|wc|u=%s] save user mapping failed: %v", userName, err)
		}
	}
	return Rsp{Username: p.UserId, GameUrl: resp.LaunchURL, Sid: resp.Sid}, nil
}
