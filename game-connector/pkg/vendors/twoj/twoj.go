// Package twoj is the 2J vendor: game launch, request signing, the round state and the settlement sweeper.
// Wallet callbacks are in internal/logic/twoj.
//
// 2J calls /2j/balance/get, /2j/member/profile, /2j/order/transfer, /2j/order/batch_transfer and
// /2j/order/business. Every call is signed in the query string: mch, ts and sign = md5(body + ts + secret).
// Amounts are integer "li" (1 yuan = 1000 li).
package twoj

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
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

	"github.com/zeromicro/go-zero/core/stores/redis"
)

const Code = "2J"

// Config is t_vendor_config.settings for 2J.
type Config struct {
	ApiURL    string `json:"api_url"`
	MchID     string `json:"mch_id"`
	SecretKey string `json:"secret_key"`
	// ReportURL is the Summary API root (/api/all/history); only the sweeper uses it.
	ReportURL string `json:"report_url"`
}

func (c *Config) Validate() error {
	if c.SecretKey == "" {
		return errors.New("secret_key is required")
	}
	return nil
}

func LoadConfig(ctx context.Context, s *vendorcfg.Store) (Config, error) {
	return vendorcfg.Load[Config](ctx, s, Code)
}

// Sign is hex(md5(body + ts + key)).
func Sign(body []byte, ts, key string) string {
	sum := md5.Sum([]byte(string(body) + ts + key))
	return hex.EncodeToString(sum[:])
}

// SignOK checks the query-string signature of a callback. An empty secret never matches.
func (c Config) SignOK(body []byte, mch, ts, sign string) bool {
	return c.SecretKey != "" && mch == c.MchID && subtle.ConstantTimeCompare([]byte(Sign(body, ts, c.SecretKey)), []byte(sign)) == 1
}

// ---- round state ----------------------------------------------------------------------------------

// Round is the state kept once a round (draw_id) has been settled. A wallet order settles only once, so each
// further payout of the round takes back the Paid total and settles again with Paid plus the new amount.
type Round struct {
	Stake float64 `json:"s"`
	Paid  float64 `json:"p"`
	// Final: the sweeper settled the round from 2J's history; a payout callback after that is ignored.
	Final bool `json:"f,omitempty"`
}

// Rounds keeps Round in Redis under the legacy key (which, as in the legacy code, starts "wallet:" twice).
type Rounds struct{ rds *redis.Redis }

func NewRounds(rds *redis.Redis) *Rounds { return &Rounds{rds: rds} }

func roundKey(user, draw string) string { return "wallet:wallet:2j:round:" + user + ":" + draw }

func (r *Rounds) Set(ctx context.Context, user, draw string, v Round) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return r.rds.SetexCtx(ctx, roundKey(user, draw), string(b), int((72 * time.Hour).Seconds()))
}

// Get returns nil when the round has no state.
func (r *Rounds) Get(ctx context.Context, user, draw string) *Round {
	s, err := r.rds.GetCtx(ctx, roundKey(user, draw))
	if err != nil || s == "" {
		return nil
	}
	var v Round
	if json.Unmarshal([]byte(s), &v) != nil {
		return nil
	}
	return &v
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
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
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type launchReq struct {
	OpID              string `json:"op_id"`
	GameID            int    `json:"game_id"`
	Lang              string `json:"lang,omitempty"`
	Backlink          string `json:"backlink,omitempty"`
	DeviceType        int    `json:"device_type,omitempty"`
	AutoCreateAccount bool   `json:"auto_create_account"`
}

// Launch asks 2J for the game URL; auto_create_account makes the player on first launch.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	cfg, err := LoadConfig(ctx, l.cfg)
	if err != nil {
		return nil, err
	}
	if cfg.ApiURL == "" || cfg.MchID == "" || cfg.SecretKey == "" {
		return nil, errors.New("2j: api_url / mch_id / secret_key not configured")
	}
	p := req.Param
	gameID, err := strconv.Atoi(p.GameVenKey)
	if err != nil {
		return nil, fmt.Errorf("2j: game_ven_key (game_id) must be an integer, got %q", p.GameVenKey)
	}
	account := p.Username
	if account == "" {
		id, _ := strconv.ParseInt(p.UserId, 10, 64)
		account = "user" + strconv.FormatInt(id, 10)
	}
	device := 1 // 2J: 1 = h5, 2 = android; ours: 1 = PC, 2+ = mobile
	if p.DeviceType >= 2 {
		device = 2
	}
	body, _ := json.Marshal(launchReq{
		OpID: account, GameID: gameID, Lang: l.catalog.Lang(ctx, Code, p.Language, "en"), Backlink: p.BackUrl,
		DeviceType: device, AutoCreateAccount: true,
	})
	ts := strconv.FormatInt(l.now().UnixMilli(), 10)
	url := fmt.Sprintf("%s/open2j/c/launch?mch=%s&ts=%s&sign=%s", strings.TrimRight(cfg.ApiURL, "/"), cfg.MchID, ts, Sign(body, ts, cfg.SecretKey))
	_, raw, err := call.PostJSON(ctx, l.http, url, body, nil)
	if err != nil {
		return nil, fmt.Errorf("2j: launch failed: %w", err)
	}
	var r struct {
		Header struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		} `json:"header"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("2j: parse response: %w", err)
	}
	if r.Header.Code != 0 || r.URL == "" {
		return nil, fmt.Errorf("2j: code=%d msg=%s", r.Header.Code, r.Header.Msg)
	}
	return Rsp{Username: account, GameUrl: r.URL}, nil
}
