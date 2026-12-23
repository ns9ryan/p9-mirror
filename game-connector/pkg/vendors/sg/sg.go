// Package sg is the SG vendor: game launch. Its wallet callbacks are in internal/logic/sg.
package sg

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/crypto"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"
)

const Code = "SG"

// Scale is SG's amount unit: integer cents.
const Scale = 100

// Config is t_vendor_config.settings for SG.
type Config struct {
	ApiURL     string `json:"api_url"`
	AesKey     string `json:"aes_key"`
	AesIv      string `json:"aes_iv"`
	MerchantId int64  `json:"merchant_id"`
}

func (c *Config) Validate() error {
	if c.ApiURL == "" || c.AesKey == "" || c.AesIv == "" || c.MerchantId == 0 {
		return errors.New("api_url, aes_key, aes_iv and merchant_id are required")
	}
	return nil
}

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
	Curr(ctx context.Context, venCode, curr, fallback string) string
	ValidateGame(ctx context.Context, venKey string) error
}

type Launcher struct {
	cfg      *vendorcfg.Store
	catalog  Catalog
	http     call.HTTPDoer
	now      func() time.Time
	endpoint func(apiURL string) string // tests point it at a local server
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, http: h, now: time.Now, endpoint: loginEndpoint}
}

type loginReq struct {
	MerchantID int64  `json:"merchant_id"`
	Account    string `json:"account"`
	GameID     int64  `json:"game_id"`
	RoomID     int64  `json:"room_id"`
	Currency   int64  `json:"currency"`
	Language   string `json:"language"` // en / pt
	Token      string `json:"token"`
	TimeStamp  int64  `json:"timestamp"` // seconds; valid for 10s
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
	Token    string `json:"token,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return r.Token }

// The legacy gateway ignored api_url for the login and always used these two hosts (a "TEMP FIX"
// left in prod); kept so a launch goes where it went before.
const (
	loginURL      = "https://auth.sggames.net/login"
	loginURLAlt   = "https://auth.sgsoftlab.com/login"
	altConfigHost = "https://owqssq.uk/sg/auth"
)

func loginEndpoint(apiURL string) string {
	if apiURL == altConfigHost {
		return loginURLAlt
	}
	return loginURL
}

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
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	gameID, _ := strconv.ParseInt(p.GameVenKey, 10, 64) // legacy: unparsable/empty -> 0
	curr, _ := strconv.ParseInt(l.catalog.Curr(ctx, Code, p.Currency, "1"), 10, 64)
	body, err := json.Marshal(loginReq{
		MerchantID: cfg.MerchantId, Account: p.Username, GameID: gameID, Currency: curr,
		Language: l.catalog.Lang(ctx, Code, p.Language, "en"), Token: hex.EncodeToString(tok), TimeStamp: l.now().Unix(),
	})
	if err != nil {
		return nil, err
	}
	enc, err := crypto.AESCBCEncrypt(body, []byte(cfg.AesKey), []byte(cfg.AesIv))
	if err != nil {
		return nil, fmt.Errorf("sign: %w", err)
	}
	url := l.endpoint(cfg.ApiURL)
	status, raw, err := call.PostJSON(ctx, l.http, url, body, map[string]string{"Authorization": hex.EncodeToString(enc)})
	if err != nil {
		return nil, fmt.Errorf("game login request failed: %w", err)
	}
	// The legacy code returned the vendor's raw response text, unparsed, as the game URL.
	game := string(raw)
	if game == "" {
		return nil, fmt.Errorf("vendor returned no game url (status %d)", status)
	}
	return Rsp{Username: p.Username, GameUrl: game}, nil
}
