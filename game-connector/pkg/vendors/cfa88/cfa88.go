// Package cfa88 is the CFA88 (cockfight) vendor: game launch and the static token its callbacks carry. Its wallet
// callbacks are in internal/logic/cfa88.
package cfa88

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "CFA88"

// HostKey is the host the shared /balance and /transfer paths are told apart by ("cfa88.vendor.prod" -> "cfa88.vendor").
const HostKey = "cfa88.vendor"

// GameKey is the one game every CFA88 order is booked under (it has to exist in t_game for CFA88).
const GameKey = "cfa88-cockfight"

// Currency is the currency of every CFA88 order.
const Currency = "USDT"

// Config is t_vendor_config.settings for CFA88 (same keys as the legacy gateway).
type Config struct {
	PartnerAccountId string `json:"partner_account_id"`
	GameClientId     string `json:"game_client_id"`
	ApiToken         string `json:"api_token"`
	ApiURL           string `json:"api_url"`
}

func (c *Config) Validate() error {
	if c.ApiToken == "" {
		return errors.New("api_token is required")
	}
	return nil
}

// TokenOK compares the callback's Authorization header with the configured token in constant time.
func (c Config) TokenOK(got string) bool {
	return c.ApiToken != "" && subtle.ConstantTimeCompare([]byte(got), []byte(c.ApiToken)) == 1
}

// ---- launch ---------------------------------------------------------------------------------------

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

// Launch logs the player in at CFA88, which creates the player on first use, and returns the game client url.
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
		return nil, errors.New("cfa88: api_url not configured")
	}
	body, _ := json.Marshal(map[string]string{"member_ref_id": p.UserId, "display_name": p.Username, "account_id": cfg.PartnerAccountId})
	_, raw, err := call.PostJSON(ctx, l.http, strings.TrimRight(cfg.ApiURL, "/")+"/api/v1/members/login", body, nil)
	if err != nil {
		return nil, fmt.Errorf("cfa88: login: %w", err)
	}
	var r struct {
		GameClientURL string `json:"game_client_url"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("cfa88: parse login: %w body=%s", err, raw)
	}
	if r.GameClientURL == "" {
		return nil, fmt.Errorf("cfa88: no game url in the login answer: %s", raw)
	}
	logx.WithContext(ctx).Infof("[login|cfa88|u=%s] login ok", p.UserId)
	return Rsp{Username: p.Username, GameUrl: r.GameClientURL}, nil
}
