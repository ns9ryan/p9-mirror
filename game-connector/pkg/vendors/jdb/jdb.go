// Package jdb is the JDB (RT775JDB) vendor: game launch, the AES wrapping of its calls, and the markers its seamless
// wallet leaves between calls. Its callbacks are in internal/logic/jdb.
//
// Both directions send a form with the field "x": the call as JSON, AES-CBC encrypted (zero padded) and base64url
// encoded without padding.
package jdb

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// Code is the vendor code of t_vendor_config and of the wallet.
const Code = "RT775JDB"

// Config is t_vendor_config.settings for JDB (same keys as the legacy gateway).
type Config struct {
	ApiURL      string   `json:"api_url"`
	DC          string   `json:"dc"`
	Parent      string   `json:"parent"`
	Key         string   `json:"key"`
	IV          string   `json:"iv"`
	DefaultLang string   `json:"default_lang"`
	AllowedIPs  []string `json:"allowed_ips"`
}

func (c *Config) Validate() error {
	if c.Key == "" || c.IV == "" {
		return errors.New("key and iv are required")
	}
	return nil
}

// IPAllowed reports whether a caller may use the wallet endpoint; with no list every caller may.
func (c Config) IPAllowed(ip string) bool {
	return len(c.AllowedIPs) == 0 || slices.Contains(c.AllowedIPs, ip)
}

// Encrypt wraps a JSON body for JDB: AES-CBC, zero padded, base64url without padding.
func Encrypt(plain, key, iv string) (string, error) {
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}
	if len(iv) != aes.BlockSize {
		return "", errors.New("jdb: iv must be 16 bytes")
	}
	b := append([]byte(plain), make([]byte, aes.BlockSize-len(plain)%aes.BlockSize)...)
	out := make([]byte, len(b))
	cipher.NewCBCEncrypter(block, []byte(iv)).CryptBlocks(out, b)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

// Decrypt undoes Encrypt.
func Decrypt(enc, key, iv string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(enc, "="))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}
	if len(iv) != aes.BlockSize || len(raw) == 0 || len(raw)%aes.BlockSize != 0 {
		return "", errors.New("jdb: bad iv or ciphertext length")
	}
	out := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, []byte(iv)).CryptBlocks(out, raw)
	return string(bytes.TrimRight(out, "\x00")), nil
}

// ---- state ----------------------------------------------------------------------------------------

// State keeps two kinds of marker: the keys JDB cancelled (so a late bet for one is refused), and what each bet has
// been paid, by settle (so a settle can be undone or added to).
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

func cancelledKey(user, key string) string { return "jdb:cancelled:" + user + ":" + key }
func paidKey(user, key string) string      { return "jdb:paid:" + user + ":" + key }

func (s *State) MarkCancelled(ctx context.Context, user, key string) {
	_ = s.rds.SetexCtx(ctx, cancelledKey(user, key), "1", int(time.Hour.Seconds()))
}

func (s *State) WasCancelled(ctx context.Context, user, key string) bool {
	ok, _ := s.rds.ExistsCtx(ctx, cancelledKey(user, key))
	return ok
}

// PaidSum is the minor units paid on a bet so far across its settles, and whether it was settled at all.
func (s *State) PaidSum(ctx context.Context, user, key string) (sum int64, settled bool) {
	m, _ := s.rds.HgetallCtx(ctx, paidKey(user, key))
	for _, v := range m {
		n, _ := strconv.ParseInt(v, 10, 64)
		sum += n
	}
	return sum, len(m) > 0
}

// MarkPaid records what the settle named by field paid on the bet, in minor units.
func (s *State) MarkPaid(ctx context.Context, user, key, field string, minor int64) {
	k := paidKey(user, key)
	_ = s.rds.HsetCtx(ctx, k, field, strconv.FormatInt(minor, 10))
	_ = s.rds.ExpireCtx(ctx, k, int((30 * 24 * time.Hour).Seconds()))
}

// HasSettle reports whether the settle named by field was already applied to the bet.
func (s *State) HasSettle(ctx context.Context, user, key, field string) bool {
	ok, _ := s.rds.HexistsCtx(ctx, paidKey(user, key), field)
	return ok
}

func (s *State) ClearPaid(ctx context.Context, user, key string) {
	_, _ = s.rds.DelCtx(ctx, paidKey(user, key))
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
	now     func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, http: h, now: time.Now}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type launchReq struct {
	Action     int    `json:"action"`
	Ts         int64  `json:"ts"`
	Parent     string `json:"parent"`
	Uid        string `json:"uid"`
	Lang       string `json:"lang,omitempty"`
	GType      string `json:"gType,omitempty"`
	MType      string `json:"mType,omitempty"`
	WindowMode string `json:"windowMode,omitempty"`
	IsAPP      bool   `json:"isAPP"`
	LobbyURL   string `json:"lobbyURL,omitempty"`
}

// Launch asks JDB for a game url (action 21). game_ven_key is "<gType>-<mType>"; with none the lobby opens.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.ApiURL == "" || cfg.DC == "" || cfg.Parent == "" {
		return nil, errors.New("jdb: api_url / dc / parent / key / iv not configured")
	}
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if _, err := currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("jdb: %w", err)
		}
	}
	account := strings.ToLower(p.Username)
	if account == "" {
		id, _ := strconv.ParseInt(p.UserId, 10, 64)
		account = "user" + strconv.FormatInt(id, 10)
	}
	def := cfg.DefaultLang
	if def == "" {
		def = "en"
	}
	body := launchReq{Action: 21, Ts: l.now().UnixMilli(), Parent: cfg.Parent, Uid: account, Lang: l.catalog.Lang(ctx, Code, p.Language, def)}
	if key := p.GameVenKey; key != "" {
		g, m, found := strings.Cut(key, "-")
		_, e1 := strconv.Atoi(g)
		_, e2 := strconv.Atoi(m)
		if !found || e1 != nil || e2 != nil {
			return nil, fmt.Errorf("jdb: game_ven_key %q is not <gType>-<mType>", key)
		}
		body.GType, body.MType = g, m
		if p.BackUrl != "" {
			body.WindowMode, body.LobbyURL = "2", p.BackUrl
		}
	}
	plain, _ := json.Marshal(body)
	x, err := Encrypt(string(plain), cfg.Key, cfg.IV)
	if err != nil {
		return nil, fmt.Errorf("jdb: encrypt: %w", err)
	}
	_, raw, err := call.Do(ctx, l.http, "POST", cfg.ApiURL, []byte("dc="+url.QueryEscape(cfg.DC)+"&x="+x), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return nil, fmt.Errorf("jdb: launch request failed: %w", err)
	}
	var r struct {
		Status  string `json:"status"`
		ErrText string `json:"err_text"`
		Path    string `json:"path"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("jdb: parse response: %w", err)
	}
	if r.Status != "0000" || r.Path == "" {
		return nil, fmt.Errorf("jdb: status=%s err=%s", r.Status, r.ErrText)
	}
	logx.WithContext(ctx).Infof("[login|jdb|u=%s] login ok", account)
	return Rsp{Username: account, GameUrl: r.Path}, nil
}
