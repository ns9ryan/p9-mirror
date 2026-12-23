// Package awc is the AWC (Asia Gaming Hub) vendor: game launch, the callback message shapes and the small
// pieces of state the wallet callbacks need. The callbacks themselves are in internal/logic/awc.
//
// AWC calls one endpoint with a form-encoded body: key=<cert>&message=<json>. The cert is the static secret
// agreed with AWC (no per-request signature). Its API towards us (createMember, login) is form-encoded too.
package awc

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
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
)

const Code = "AWC"

// FallbackCurrency is used when neither the player nor the vendor config names a currency.
const FallbackCurrency = "USD"

// Config is t_vendor_config.settings for AWC (same keys as the legacy gateway).
type Config struct {
	Cert       string `json:"cert"`         // authenticates AWC's callbacks, and is sent on our own calls
	AgentId    string `json:"agent_id"`     // our agent id at AWC
	BaseAPIURL string `json:"base_api_url"` // AWC's API host
	BetLimit   string `json:"bet_limit"`    // createMember betLimit JSON; DefaultBetLimit when empty
}

func (c *Config) Validate() error {
	if c.Cert == "" {
		return errors.New("cert is required")
	}
	return nil
}

// KeyOK compares the callback's key with the cert in constant time. An empty cert never matches.
func KeyOK(got, cert string) bool {
	return cert != "" && subtle.ConstantTimeCompare([]byte(got), []byte(cert)) == 1
}

// DefaultBetLimit is the SEXYBCRT LIVE limit createMember needs (USD limitIds 280701 to 280705). Set bet_limit in
// the vendor config to change it without a deploy.
const DefaultBetLimit = `{"SEXYBCRT":{"LIVE":{"limitId":[280701,280702,280703,280704,280705]}}}`

// ---- callback messages ----------------------------------------------------------------------------

// Message is the decoded "message" field. getBalance carries UserId; every other action carries Txns.
type Message struct {
	Action string `json:"action"`
	UserId string `json:"userId"`
	Txns   []Txn  `json:"txns"`
}

// Txn is one item of txns; the fields used by the different actions are all here.
type Txn struct {
	PlatformTxId       string          `json:"platformTxId"`
	RefPlatformTxId    string          `json:"refPlatformTxId"`
	RefundPlatformTxId string          `json:"refundPlatformTxId"`
	UserId             string          `json:"userId"`
	Currency           string          `json:"currency"`
	Platform           string          `json:"platform"`
	GameType           string          `json:"gameType"`
	GameCode           string          `json:"gameCode"`
	GameName           string          `json:"gameName"`
	BetType            string          `json:"betType"`
	BetAmount          float64         `json:"betAmount"`
	AdjustAmount       float64         `json:"adjustAmount"`  // adjustBet: the part of the bet to give back
	WinAmount          float64         `json:"winAmount"`     // settle, betNSettle, refund: gross payout
	Turnover           float64         `json:"turnover"`      // valid bet
	RequireAmount      float64         `json:"requireAmount"` // betNSettle: balance the player must have
	BetTime            string          `json:"betTime"`
	TxTime             string          `json:"txTime"`
	UpdateTime         string          `json:"updateTime"`
	RoundId            string          `json:"roundId"`
	SettleType         string          `json:"settleType"`
	VoidType           int             `json:"voidType"`
	IsPremium          bool            `json:"isPremium"`
	Amount             float64         `json:"amount"` // give: the bonus
	PromotionTxId      string          `json:"promotionTxId"`
	PromotionId        string          `json:"promotionId"`
	PromotionTypeId    string          `json:"promotionTypeId"`
	Tip                float64         `json:"tip"`
	TipType            string          `json:"type"`
	JackpotBetAmount   float64         `json:"jackpotBetAmount"`
	JackpotWinAmount   float64         `json:"jackpotWinAmount"`
	GameInfo           json.RawMessage `json:"gameInfo"`
	TipInfo            json.RawMessage `json:"tipInfo"`
}

// GameKey is the game's ven_key: "platform:gameType:gameCode" (the key AWC games are stored under, so a
// launch can name the game). Callbacks send the three parts apart.
func (t Txn) GameKey() string { return t.Platform + ":" + t.GameType + ":" + t.GameCode }

// ---- launch ---------------------------------------------------------------------------------------

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

type Launcher struct {
	cfg  *vendorcfg.Store
	cur  Currencies
	http call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, cur Currencies, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, cur: cur, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

type reply struct {
	Status string `json:"status"`
	Desc   string `json:"desc"`
	Url    string `json:"url"`
}

// post sends a form to AWC and decodes the answer; "0000" is the only success status.
func (l *Launcher) post(ctx context.Context, cfg Config, path string, form url.Values) (reply, error) {
	u := strings.TrimRight(cfg.BaseAPIURL, "/") + path
	_, raw, err := call.Do(ctx, l.http, "POST", u, []byte(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return reply{}, fmt.Errorf("awc: %s: %w", path, err)
	}
	var r reply
	if err := json.Unmarshal(raw, &r); err != nil {
		return reply{}, fmt.Errorf("awc: parse %s: %w body=%s", path, err, raw)
	}
	if r.Status != "0000" {
		return r, fmt.Errorf("awc: %s status=%s desc=%s", path, r.Status, r.Desc)
	}
	return r, nil
}

// Launch makes sure the player exists on AWC and asks for a game url: the lobby, or one game when game_ven_key is
// "platform:gameType:gameCode".
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	if cfg.AgentId == "" {
		return nil, errors.New("awc: agent_id not configured")
	}
	if cfg.BaseAPIURL == "" {
		return nil, errors.New("awc: base_api_url not configured")
	}
	const lang = "en"
	userID := p.UserId

	ccy := currency.Normalize(FallbackCurrency)
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("awc: %w", err)
		}
	}

	// AWC documents no "already exists" status, so a createMember failure (most often a duplicate userId) is only
	// logged: the login that follows says whether the player is usable.
	betLimit := cfg.BetLimit
	if betLimit == "" {
		betLimit = DefaultBetLimit
	}
	if _, err := l.post(ctx, cfg, "/wallet/createMember", url.Values{
		"cert": {cfg.Cert}, "agentId": {cfg.AgentId}, "userId": {userID}, "currency": {ccy}, "language": {lang}, "betLimit": {betLimit},
	}); err != nil {
		logx.WithContext(ctx).Infof("[login|awc|u=%s] createMember failed, logging in anyway: %v", userID, err)
	}

	form := url.Values{
		"cert": {cfg.Cert}, "agentId": {cfg.AgentId}, "userId": {userID}, "language": {lang},
		"isMobileLogin": {fmt.Sprint(p.DeviceType >= 2)},
	}
	if p.BackUrl != "" {
		form.Set("externalURL", p.BackUrl)
	}
	path := "/wallet/login"
	if parts := strings.SplitN(p.GameVenKey, ":", 3); len(parts) == 3 {
		form.Set("platform", parts[0])
		form.Set("gameType", parts[1])
		form.Set("gameCode", parts[2])
		path = "/wallet/doLoginAndLaunchGame"
	}
	r, err := l.post(ctx, cfg, path, form)
	if err != nil {
		return nil, err
	}
	if r.Url == "" {
		return nil, errors.New("awc: empty url in login response")
	}
	return Rsp{Username: userID, GameUrl: r.Url}, nil
}
