// Package win568 is the 568WIN vendor: game launch (register the player, then ask for a login url) and the settings its
// wallet callbacks check. The callbacks themselves are in internal/logic/win568.
package win568

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "568WIN"

// Config is t_vendor_config.settings for 568WIN (same keys as the legacy gateway).
type Config struct {
	APIBaseURL       string   `json:"api_base_url"`      // https://api.568win.com (prod) / https://test-api.568win.com (test)
	CompanyKey       string   `json:"company_key"`       // outbound calls (us -> 568Win)
	SeamlessKey      string   `json:"seamless_key"`      // inbound callback check (568Win -> us)
	ServerID         string   `json:"server_id"`         //
	Agent            string   `json:"agent"`             // parent agent username for register-player
	DefaultPortfolio string   `json:"default_portfolio"` // fallback when game_ven_key carries no portfolio, e.g. "SeamlessGame"
	DefaultLang      string   `json:"default_lang"`      // default "en"
	Portfolios       []string `json:"portfolios"`        // only the legacy reconciliation sweeper read this
	AllowedIPs       []string `json:"allowed_ips"`       // optional; empty = allow all
}

func (c *Config) Validate() error { return nil }

// IPAllowed reports whether a callback may come from ip. An empty list allows every address.
func (c Config) IPAllowed(ip string) bool {
	return len(c.AllowedIPs) == 0 || slices.Contains(c.AllowedIPs, ip)
}

// KeyOK compares the CompanyKey of a callback with seamless_key in constant time. An empty key never matches.
func (c Config) KeyOK(key string) bool {
	if key == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(key), []byte(c.SeamlessKey)) == 1
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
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
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type apiError struct {
	ID  int    `json:"id"`
	Msg string `json:"msg"`
}

type registerPlayerReq struct {
	Username   string `json:"Username"`
	Agent      string `json:"Agent"`
	UserGroup  string `json:"UserGroup"`
	CompanyKey string `json:"CompanyKey"`
	ServerID   string `json:"ServerId"`
}

type registerPlayerRsp struct {
	ServerID string   `json:"serverId"`
	Error    apiError `json:"error"`
}

type loginReq struct {
	Username   string `json:"Username"`
	Portfolio  string `json:"Portfolio,omitempty"`
	Lang       string `json:"Lang,omitempty"`
	Device     string `json:"Device,omitempty"`
	OddStyle   string `json:"OddStyle,omitempty"`
	OddsMode   string `json:"OddsMode,omitempty"`
	Theme      string `json:"Theme,omitempty"`
	GpID       int    `json:"GpId,omitempty"`
	GameID     int    `json:"GameId,omitempty"`
	ProductID  int    `json:"ProductId,omitempty"` // Casino only
	CompanyKey string `json:"CompanyKey"`
	ServerID   string `json:"ServerId"`
}

type loginRsp struct {
	URL      string   `json:"url"`
	ServerID string   `json:"serverId"`
	Error    apiError `json:"error"`
}

// productTypeToPortfolio maps 568Win's ProductType codes (the ones the wallet callbacks carry) to the login Portfolio they
// launch: 1 Sportsbook, 3 SBO Games, 5 Virtual Sports, 7 568Win Live Casino, 9 Seamless Game Provider.
var productTypeToPortfolio = map[int]string{
	1: "SportsBook",
	3: "Games",
	5: "VirtualSports",
	7: "Casino",
	9: "SeamlessGame",
}

// parseGameVenKey splits "ProductType-GameType" (e.g. "1-1" Sports, "9-5" a Seamless game). ProductType selects the portfolio;
// GameType is passed on as GameId for portfolios that take one. An empty key or an unknown ProductType falls back to the
// configured default portfolio.
func parseGameVenKey(key, fallback string) (portfolio string, gameID int) {
	parts := strings.Split(key, "-")
	portfolio = fallback
	if len(parts) > 0 {
		if pt, err := strconv.Atoi(parts[0]); err == nil {
			if p, ok := productTypeToPortfolio[pt]; ok {
				portfolio = p
			}
		}
	}
	if len(parts) > 1 {
		gameID, _ = strconv.Atoi(parts[1])
	}
	return
}

// Launch registers the player (a "username exists" answer counts as success), then returns a fresh launch url. The token in
// the url lives 20 seconds, so it is never cached.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.APIBaseURL == "" || cfg.CompanyKey == "" || cfg.ServerID == "" || cfg.Agent == "" {
		return nil, errors.New("win568: api_base_url/company_key/server_id/agent not configured")
	}
	account := p.Username
	if account == "" {
		id, _ := strconv.ParseInt(strings.TrimSpace(p.UserId), 10, 64)
		account = "user" + strconv.FormatInt(id, 10)
	}
	// only checks that the player's currency is one the vendor takes
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if _, err := currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("win568: %w", err)
		}
	}
	fallbackLang := cfg.DefaultLang
	if fallbackLang == "" {
		fallbackLang = "en"
	}
	lang := l.catalog.Lang(ctx, Code, p.Language, fallbackLang)
	fallbackPortfolio := cfg.DefaultPortfolio
	if fallbackPortfolio == "" {
		fallbackPortfolio = "SeamlessGame"
	}
	portfolio, gameID := parseGameVenKey(p.GameVenKey, fallbackPortfolio)
	device := "d"
	if p.DeviceType == 2 || p.DeviceType == 3 {
		device = "m"
	}

	base := strings.TrimRight(cfg.APIBaseURL, "/")
	if err := l.registerPlayer(ctx, base, cfg, account); err != nil {
		return nil, err
	}
	gameURL, err := l.loginPlayer(ctx, base, cfg, account, portfolio, lang, device, gameID)
	if err != nil {
		return nil, err
	}
	logx.WithContext(ctx).Infof("[login|win568|u=%s] login ok portfolio=%s", account, portfolio)
	return Rsp{Username: account, GameUrl: gameURL}, nil
}

func (l *Launcher) registerPlayer(ctx context.Context, base string, cfg Config, username string) error {
	body, err := json.Marshal(registerPlayerReq{Username: username, Agent: cfg.Agent, UserGroup: "a", CompanyKey: cfg.CompanyKey, ServerID: cfg.ServerID})
	if err != nil {
		return fmt.Errorf("win568: marshal register-player: %w", err)
	}
	// the {error:{id,msg}} payload rides non-200 statuses too (302 "username exists"), so the status is not checked
	_, raw, err := call.PostJSON(ctx, l.http, base+"/web-root/restricted/player/register-player.aspx", body, nil)
	if err != nil {
		return fmt.Errorf("win568: register-player: %w", err)
	}
	var rsp registerPlayerRsp
	if err := json.Unmarshal(raw, &rsp); err != nil {
		return fmt.Errorf("win568: parse register-player response: %w body=%s", err, raw)
	}
	// 0 registered; 302 / 4103 username already exists: both leave a usable player
	if rsp.Error.ID == 0 || rsp.Error.ID == 302 || rsp.Error.ID == 4103 {
		return nil
	}
	return fmt.Errorf("win568: register-player failed id=%d msg=%s", rsp.Error.ID, rsp.Error.Msg)
}

func (l *Launcher) loginPlayer(ctx context.Context, base string, cfg Config, username, portfolio, lang, device string, gameID int) (string, error) {
	body := loginReq{Username: username, Lang: lang, Device: device, CompanyKey: cfg.CompanyKey, ServerID: cfg.ServerID}
	switch portfolio {
	case "Casino":
		// the new login wants Portfolio="Casino" explicitly; the game_ven_key's second segment is the Casino product id
		body.Portfolio = portfolio
		body.ProductID = gameID
	case "SportsBook", "568WinSportsbook":
		body.Portfolio = portfolio
		body.OddStyle = "MY"
		body.OddsMode = "double"
		if portfolio == "SportsBook" {
			body.Theme = "sbomain"
		}
	default: // ThirdPartySportsBook, SeamlessGame, Games, VirtualSports: GpId/GameId, no odds parameters
		// ponytail: the legacy GpId came from parseGameVenKey, which never set it (always 0, omitted); same here.
		body.Portfolio = portfolio
		body.GameID = gameID
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("win568: marshal login: %w", err)
	}
	status, raw, err := call.PostJSON(ctx, l.http, base+"/web-root/restricted/player/v2/login.aspx", payload, nil)
	if err != nil {
		return "", fmt.Errorf("win568: login: %w", err)
	}
	if status != 200 {
		return "", fmt.Errorf("win568: login: http status %d", status)
	}
	var rsp loginRsp
	if err := json.Unmarshal(raw, &rsp); err != nil {
		return "", fmt.Errorf("win568: parse login response: %w body=%s", err, raw)
	}
	if rsp.Error.ID != 0 {
		return "", fmt.Errorf("win568: login failed id=%d msg=%s", rsp.Error.ID, rsp.Error.Msg)
	}
	if rsp.URL == "" {
		return "", errors.New("win568: empty login url")
	}
	// the url comes without a scheme ("//host/path")
	return "https:" + rsp.URL, nil
}
