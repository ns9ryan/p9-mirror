// Package spadegaming is the SpadeGaming (RT775SPADEGAMING) vendor: game launch, the request digest, and the markers a
// cancel that comes before its bet leaves. Its wallet callbacks are in internal/logic/spadegaming.
//
// Both directions are JSON with a Digest header: hex md5 of the body followed by secret_key.
package spadegaming

import (
	"context"
	"crypto/md5"
	"crypto/rand"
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
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// Code is the vendor code of t_vendor_config and of the wallet.
const Code = "RT775SPADEGAMING"

// FallbackCurrency is used when the player's wallet currency is not known (SpadeGaming calls Tether "UST").
const FallbackCurrency = "UST"

// Config is t_vendor_config.settings for SpadeGaming (same keys as the legacy gateway).
type Config struct {
	ApiURL       string `json:"api_url"`
	MerchantCode string `json:"merchant_code"`
	// SecretKey may be empty: SpadeGaming's staging checks the md5 of the body alone, and a key makes it refuse.
	SecretKey string `json:"secret_key"`
}

func (c *Config) Validate() error {
	if c.MerchantCode == "" {
		return errors.New("merchant_code is required")
	}
	return nil
}

// Digest is hex(md5(body + secretKey)).
func Digest(body []byte, secretKey string) string {
	sum := md5.Sum(append(append([]byte{}, body...), secretKey...))
	return hex.EncodeToString(sum[:])
}

// DigestOK compares a Digest header (any case) with the digest of body in constant time.
func (c Config) DigestOK(body []byte, got string) bool {
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(got)), []byte(Digest(body, c.SecretKey))) == 1
}

// IsFishing: fishing game codes are "F-...". Their type 1 transfer is the buy-in, not the turnover, so their valid
// bet comes from SpadeGaming's bet history instead of the stake.
func IsFishing(gameCode string) bool { return strings.HasPrefix(gameCode, "F-") }

// ---- pending cancels ------------------------------------------------------------------------------

// State keeps the cancels that arrived before the bet they cancel.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

// The legacy key, so a cancel parked by one gateway stops the bet the other receives.
func pendingKey(account, transferID string) string {
	return "pending_rollback:" + account + ":" + transferID
}

// MarkPendingCancel remembers that the bet transferID was cancelled before it arrived.
func (s *State) MarkPendingCancel(ctx context.Context, account, transferID string, amount float64, ccy string) error {
	b, _ := json.Marshal(map[string]any{"amount": amount, "currency": ccy, "createdAt": time.Now()})
	return s.rds.SetexCtx(ctx, pendingKey(account, transferID), string(b), int(time.Hour.Seconds()))
}

// HasPendingCancel reports whether transferID was cancelled before it arrived.
func (s *State) HasPendingCancel(ctx context.Context, account, transferID string) bool {
	v, err := s.rds.GetCtx(ctx, pendingKey(account, transferID))
	return err == nil && v != ""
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

type acctInfo struct {
	AcctID   string `json:"acctId"`
	UserName string `json:"userName,omitempty"`
	Currency string `json:"currency"`
}

type authorizeReq struct {
	MerchantCode string   `json:"merchantCode"`
	AcctInfo     acctInfo `json:"acctInfo"`
	Token        string   `json:"token"`
	AcctIP       string   `json:"acctIp"`
	Game         string   `json:"game"`
	Language     string   `json:"language,omitempty"`
	ExitURL      string   `json:"exitUrl,omitempty"`
	SerialNo     string   `json:"serialNo"`
	Mobile       bool     `json:"mobile"`
}

func hexID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Launch asks SpadeGaming for an E-game launch url (getAuthorize). Its callbacks carry no token, they name the player
// by acctId, so the token made here is not kept.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.ApiURL == "" {
		return nil, errors.New("spadegaming: api_url / merchant_code not configured")
	}
	if p.GameVenKey == "" {
		return nil, errors.New("spadegaming: game_ven_key (game code) is required")
	}
	account := p.Username
	if account == "" {
		id, _ := strconv.ParseInt(p.UserId, 10, 64)
		account = "user" + strconv.FormatInt(id, 10)
	}
	ccy := currency.Normalize(FallbackCurrency)
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("spadegaming: %w", err)
		}
	}
	token, err := hexID()
	if err != nil {
		return nil, err
	}
	serial, _ := hexID()
	ip := p.Ip
	if ip == "" {
		ip = "127.0.0.1" // acctIp is mandatory; a caller that does not pass the player's gets a placeholder
	}
	body, _ := json.Marshal(authorizeReq{
		MerchantCode: cfg.MerchantCode, AcctInfo: acctInfo{AcctID: strings.ToUpper(account), UserName: strings.ToUpper(account), Currency: ccy},
		Token: token, AcctIP: ip, Game: p.GameVenKey, Language: l.catalog.Lang(ctx, Code, p.Language, "en_US"), ExitURL: p.BackUrl, SerialNo: serial,
		Mobile: p.DeviceType >= 2,
	})
	_, raw, err := call.PostJSON(ctx, l.http, cfg.ApiURL, body, map[string]string{"API": "getAuthorize", "DataType": "JSON", "Digest": Digest(body, cfg.SecretKey)})
	if err != nil {
		return nil, fmt.Errorf("spadegaming: getAuthorize failed: %w", err)
	}
	var r struct {
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		GameURL string `json:"gameUrl"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("spadegaming: parse response: %w body=%s", err, raw)
	}
	if r.Code != 0 || r.GameURL == "" {
		return nil, fmt.Errorf("spadegaming: code=%d msg=%s", r.Code, r.Msg)
	}
	logx.WithContext(ctx).Infof("[login|spadegaming|u=%s] login ok", account)
	return Rsp{Username: account, GameUrl: r.GameURL}, nil
}
