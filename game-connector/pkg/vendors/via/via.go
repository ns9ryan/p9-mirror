// Package via is the ViA (live casino) vendor: game launch. Its wallet callbacks are in internal/logic/via.
package via

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "VIA"

// FallbackCurrency is the currency of ViA's orders when the vendor config lists none.
const FallbackCurrency = "USD"

const (
	gameProviderID  = "BS_LIVE" // the only game provider ViA defines
	registerPath    = "/core-service/api/v1/player/register"
	launchPath      = "/core-service/api/v1/player/launch"
	codeDupRegister = 1020 // already registered: fine
)

// Config is t_vendor_config.settings for ViA (same keys as the legacy gateway, plus bonus_game_key).
type Config struct {
	BaseAPIURL string `json:"base_api_url"`
	VendorId   string `json:"vendor_id"`
	ApiKey     string `json:"api_key"`
	Token      string `json:"token"`
	// BonusGameKey is the game the BONUS credits are booked under. The legacy gateway sent none; the wallet here needs
	// one, so BONUS credits are refused until it is set (it has to exist in t_game for ViA).
	BonusGameKey string `json:"bonus_game_key"`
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
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username  string `json:"username"`
	GameUrl   string `json:"game_url"`
	ExpiresIn int    `json:"expires_in"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type apiResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		RedirectUrl string `json:"redirectUrl"`
	} `json:"data"`
}

func (l *Launcher) post(ctx context.Context, cfg Config, path string, body any) (apiResp, error) {
	b, _ := json.Marshal(body)
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.BaseAPIURL, "/")+path, b, map[string]string{"authorization": cfg.Token})
	if len(raw) == 0 {
		if err != nil {
			return apiResp{}, err
		}
		return apiResp{}, errors.New("empty body")
	}
	var r apiResp
	if jerr := json.Unmarshal(raw, &r); jerr != nil {
		if err != nil {
			return apiResp{}, err
		}
		return apiResp{}, fmt.Errorf("parse: %w body=%s", jerr, raw)
	}
	return r, nil
}

// Launch registers the player (a duplicate is fine) and asks for the game's redirect url.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.BaseAPIURL == "" || cfg.VendorId == "" || cfg.Token == "" {
		return nil, errors.New("via: base_api_url / vendor_id / token not configured")
	}
	account := p.Username
	if account == "" {
		id, _ := strconv.ParseInt(p.UserId, 10, 64)
		account = "user" + strconv.FormatInt(id, 10)
	}
	if p.GameVenKey != "" {
		if err := l.catalog.ValidateGame(ctx, p.GameVenKey); err != nil {
			return nil, fmt.Errorf("via: %w", err)
		}
	}
	reg, err := l.post(ctx, cfg, registerPath, map[string]string{"vendorId": cfg.VendorId, "vendorPlayerId": account, "nickname": account})
	if err != nil {
		return nil, fmt.Errorf("via: register request failed: %w", err)
	}
	if reg.Code != 0 && reg.Code != codeDupRegister {
		return nil, fmt.Errorf("via: register vendor error code=%d msg=%s", reg.Code, reg.Message)
	}
	lc := map[string]any{"device": "H5"}
	if p.GameVenKey != "" {
		lc["gameCode"] = p.GameVenKey
	}
	r, err := l.post(ctx, cfg, launchPath, map[string]any{
		"gameProviderId": gameProviderID, "langKey": l.catalog.Lang(ctx, Code, p.Language, "en"), "vendorId": cfg.VendorId,
		"vendorPlayerId": account, "launchConfig": lc,
	})
	if err != nil {
		return nil, fmt.Errorf("via: launch request failed: %w", err)
	}
	if r.Code != 0 || r.Data.RedirectUrl == "" {
		return nil, fmt.Errorf("via: vendor error code=%d msg=%s", r.Code, r.Message)
	}
	logx.WithContext(ctx).Infof("[login|via|u=%s] login ok", account)
	return Rsp{Username: account, GameUrl: r.Data.RedirectUrl}, nil
}
