// Package xpg is the XPG vendor: game launch (and, later, wallet callbacks and sweeper).
package xpg

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/crypto"

	"github.com/zeromicro/go-zero/core/logx"
)

// Code is the vendor code (t_vendor_config.code and the login ven_code).
const Code = "XPG"

// Scale is XPG's amount unit: its API sends integer cents.
const Scale = 100

// Config is t_vendor_config.settings for XPG.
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

// Catalog is what the launcher needs from the shared catalog (defined here, where it is used).
type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
	ValidateGame(ctx context.Context, venKey string) error
}

// HTTPDoer is satisfied by *http.Client.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type Launcher struct {
	cfg     *vendorcfg.Store
	catalog Catalog
	http    HTTPDoer
	now     func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, h HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, http: h, now: time.Now}
}

// loginReq is the body XPG expects; it is also what gets encrypted into Authorization.
type loginReq struct {
	MerchantID int64  `json:"merchant_id"`
	GameID     int64  `json:"game_id"`
	Account    string `json:"account"`
	Language   string `json:"language"`
	Token      string `json:"token"`
	TimeStamp  int64  `json:"time_stamp"` // seconds; XPG accepts it for 10s
}

type loginRes struct {
	Url string `json:"url"`
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
}

// GameURL and AccessToken let transports that do not know this type (the gRPC login) read the result.
func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch implements launch.Launcher.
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

	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	gameID, _ := strconv.ParseInt(p.GameVenKey, 10, 64) // legacy: unparsable/empty -> 0
	body, err := json.Marshal(loginReq{
		MerchantID: cfg.MerchantId,
		GameID:     gameID,
		Account:    p.Username,
		Language:   l.catalog.Lang(ctx, Code, p.Language, "en"),
		Token:      hex.EncodeToString(token),
		TimeStamp:  l.now().Unix(),
	})
	if err != nil {
		return nil, err
	}
	// Authorization is the hex AES-CBC of the exact JSON body.
	enc, err := crypto.AESCBCEncrypt(body, []byte(cfg.AesKey), []byte(cfg.AesIv))
	if err != nil {
		return nil, fmt.Errorf("sign: %w", err)
	}

	url := strings.TrimRight(cfg.ApiURL, "/") + "/login"
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", hex.EncodeToString(enc))

	logx.WithContext(ctx).Infof("[login|xpg|u=%s] login request → %s game_id=%d", p.Username, url, gameID) // never log body/token
	resp, err := l.http.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("game login request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	var res loginRes
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("failed to parse response (status %d): %w", resp.StatusCode, err)
	}
	if res.Url == "" { // legacy returned success with an empty URL here; that is never useful
		return nil, fmt.Errorf("vendor returned no game url (status %d)", resp.StatusCode)
	}
	return Rsp{Username: p.Username, GameUrl: res.Url}, nil
}
