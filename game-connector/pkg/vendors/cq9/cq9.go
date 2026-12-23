// Package cq9 is the CQ9 vendor: game launch (CQ9's gamelink call) and the settings its wallet callbacks check. The callbacks
// themselves are in internal/logic/cq9.
package cq9

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// Code is the t_vendor_config row of CQ9.
const Code = "CQ9"

// WalletCode is the vendor code the wallet, the game catalog and the login request know CQ9's orders under.
const WalletCode = "MT_CQ9"

// Currency is the currency CQ9 players are handled in when the wallet knows none.
const Currency = "USDT"

// Config is t_vendor_config.settings for CQ9 (same keys as the legacy gateway).
type Config struct {
	WToken        string `json:"wtoken"`         // wtoken header of the wallet callbacks
	ApiURL        string `json:"api_url"`        // base URL of CQ9's operator API
	OperatorToken string `json:"operator_token"` // Authorization header of outbound calls
	GameHall      string `json:"game_hall"`      // operator game hall code
}

func (c *Config) Validate() error { return nil }

// TokenOK compares the wtoken header of a callback in constant time. An empty token never matches.
func (c Config) TokenOK(header string) bool {
	return c.WToken != "" && subtle.ConstantTimeCompare([]byte(header), []byte(c.WToken)) == 1
}

type Launcher struct {
	cfg  *vendorcfg.Store
	http call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch calls CQ9's /gameboy/player/sw/gamelink and returns the launch url. game_ven_key is CQ9's game code.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.OperatorToken == "" {
		return nil, errors.New("cq9: operator_token not configured")
	}
	if cfg.ApiURL == "" {
		return nil, errors.New("cq9: api_url not configured")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("cq9: game_ven_key (gamecode) is required")
	}
	gameHall := cfg.GameHall
	if gameHall == "" {
		gameHall = "cq9"
	}
	lang := p.Language
	if lang == "" {
		lang = "en"
	}
	gamePlat := "web"
	if p.DeviceType == 2 || p.DeviceType == 3 {
		gamePlat = "mobile"
	}
	form := url.Values{}
	form.Set("account", p.UserId)
	form.Set("gamehall", gameHall)
	form.Set("gamecode", p.GameVenKey)
	form.Set("gameplat", gamePlat)
	form.Set("lang", lang)
	form.Set("session", uuid.NewString())
	form.Set("app", "Y")

	apiURL := cfg.ApiURL + "/gameboy/player/sw/gamelink"
	logx.WithContext(ctx).Infof("[login|cq9|u=%s] login request url=%s form=%s", p.UserId, apiURL, form.Encode())
	status, raw, err := call.Do(ctx, l.http, "POST", apiURL, []byte(form.Encode()), map[string]string{
		"Content-Type":  "application/x-www-form-urlencoded",
		"Authorization": cfg.OperatorToken,
	})
	if err != nil {
		return nil, fmt.Errorf("cq9: gamelink request failed: %v", err)
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("cq9: gamelink http status %d", status)
	}
	logx.WithContext(ctx).Infof("[login|cq9|u=%s] login response body=%s", p.UserId, raw)
	var resp struct {
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
		Status struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"status"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		logx.WithContext(ctx).Errorf("[login|cq9|u=%s] unmarshal login response failed: %v, body: %s", p.UserId, err, raw)
		return nil, fmt.Errorf("cq9: parse response failed: %v", err)
	}
	if resp.Status.Code != "0" {
		return nil, fmt.Errorf("cq9: vendor error code=%s message=%s", resp.Status.Code, resp.Status.Message)
	}
	if resp.Data.URL == "" {
		return nil, errors.New("cq9: empty game URL returned")
	}
	gameURL := resp.Data.URL
	sep := "?"
	if strings.Contains(gameURL, "?") {
		sep = "&"
	}
	return Rsp{Username: p.UserId, GameUrl: gameURL + sep + "LeaveButton=N"}, nil
}
