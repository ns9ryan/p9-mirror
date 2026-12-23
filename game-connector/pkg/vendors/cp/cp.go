// Package cp is the CP vendor: game launch and request signing. Wallet callbacks are in internal/logic/cp.
package cp

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "CP"

// Currency is what CP wallets are kept in; callbacks answer with it.
const Currency = "USDT"

// gameKey is CP's product key; the legacy gateway always used "hog".
const gameKey = "hog"

// Config is t_vendor_config.settings for CP.
type Config struct {
	ApiURL    string `json:"api_url"`
	AppId     string `json:"app_id"`
	SecretKey string `json:"secret_key"`
}

func (c *Config) Validate() error {
	if c.ApiURL == "" || c.AppId == "" || c.SecretKey == "" {
		return errors.New("api_url, app_id and secret_key are required")
	}
	return nil
}

// Sign is CP's token: the non-empty parameters (token excluded) as sorted "k=v" joined by "&", then
// "&secret=<secret>"; md5 hex, then sha1 hex, upper case.
func Sign(params map[string]string, secret string) string {
	pairs := make([]string, 0, len(params))
	for k, v := range params {
		if k != "token" && v != "" {
			pairs = append(pairs, k+"="+v)
		}
	}
	sort.Strings(pairs)
	m := md5.Sum([]byte(strings.Join(pairs, "&") + "&secret=" + secret))
	s := sha1.Sum([]byte(hex.EncodeToString(m[:])))
	return strings.ToUpper(hex.EncodeToString(s[:]))
}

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
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type apiRes struct {
	Code int64  `json:"code"`
	Msg  string `json:"msg"`
	Data string `json:"data"`
}

// post sends a signed form to path and decodes CP's {code,msg,data} answer.
func (l *Launcher) post(ctx context.Context, cfg Config, path string, params map[string]string) (apiRes, error) {
	params["token"] = Sign(params, cfg.SecretKey)
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	_, raw, err := call.Do(ctx, l.http, "POST", strings.TrimRight(cfg.ApiURL, "/")+path, []byte(form.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return apiRes{}, err
	}
	var r apiRes
	if err := json.Unmarshal(raw, &r); err != nil {
		return apiRes{}, fmt.Errorf("failed to parse response: %w", err)
	}
	return r, nil
}

// Launch logs the player in on CP, then asks for the game URL.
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
	now := strconv.FormatInt(l.now().Unix(), 10)
	// CP identifies the player by the numeric id, not the account name.
	if r, err := l.post(ctx, cfg, "/api/login", map[string]string{"appid": cfg.AppId, "game_key": gameKey, "sub_uid": p.UserId, "time": now}); err != nil {
		// Like the legacy gateway, a failing login call does not stop the launch: get_game_url decides.
		logx.WithContext(ctx).Errorf("[login|cp|u=%s] login call failed (continuing): %v", p.UserId, err)
	} else if r.Code != 0 {
		logx.WithContext(ctx).Errorf("[login|cp|u=%s] login answered code=%d msg=%s (continuing)", p.UserId, r.Code, r.Msg)
	}
	res, err := l.post(ctx, cfg, "/api/get_game_url", map[string]string{
		"appid": cfg.AppId, "game_key": gameKey, "sub_uid": p.UserId, "game_id": p.GameVenKey,
		"lang": l.catalog.Lang(ctx, Code, p.Language, "en"), "time": now,
	})
	if err != nil {
		return nil, fmt.Errorf("game login request failed: %w", err)
	}
	if res.Data == "" {
		return nil, fmt.Errorf("vendor returned no game url (code %d: %s)", res.Code, res.Msg)
	}
	return Rsp{Username: p.Username, GameUrl: res.Data}, nil
}
