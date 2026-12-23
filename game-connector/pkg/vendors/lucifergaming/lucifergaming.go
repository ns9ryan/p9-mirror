// Package lucifergaming is the LuciferGaming vendor (the OneAPI game aggregator; its providers are the sub-vendors LG_<PROVIDER>): game
// launch, the session token the launch leaves behind, the bet-record query, the pending-bet queue and the ATSUPACHI round clock the
// sweeper uses. The wallet callbacks are in internal/logic/lucifergaming, the sweeper in sweep.go.
//
// The wallet calls share their /wallet/* paths with Zhifeng and Predix; the vendor is told apart by the request host (HostKey).
package lucifergaming

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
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

const Code = "LUCIFERGAMING"

// HostKey is the host the shared /wallet/* paths are told apart by ("lucifergaming.vendor.prod" -> "lucifergaming.vendor").
const HostKey = "lucifergaming.vendor"

// ParentVenCode is the generic sub-vendor code: the balance call names no provider, and the valid-bet category lookup uses it.
const ParentVenCode = "LG_"

// Config is t_vendor_config.settings for LuciferGaming (same keys as the legacy gateway).
type Config struct {
	ApiURL     string `json:"api_url"`
	ApiKey     string `json:"x_api_key"`
	ApiSecret  string `json:"x_api_secret"`
	BackURL    string `json:"back_url"`
	LibraryURL string `json:"library_url"` // the sports renderer
}

func (c *Config) Validate() error { return nil }

// Sign is the X-Signature of a body: lower-case hex HMAC-SHA256 keyed with the secret.
func Sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// VenCodeOf turns a callback's providerCode ("red_eagle") into the sub-vendor code ("LG_RED_EAGLE"); with no provider it is the generic
// parent "LG_".
func VenCodeOf(providerCode string) string {
	if providerCode == "" {
		return ParentVenCode
	}
	return ParentVenCode + strings.ToUpper(providerCode)
}

// FullyValid reports whether a provider's bets always count in full as valid, whatever the game category.
func FullyValid(providerCode string) bool {
	switch VenCodeOf(providerCode) {
	case "LG_MI", "LG_ATSUPACHI", "LG_WOWGAMING", "LG_GAMEART":
		return true
	}
	return false
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// ---- state ----------------------------------------------------------------------------------------

// State keeps the legacy Redis keys: the session token of a launched player, the pending-bet queue's side store of the vendor's
// external transaction ids, and the ATSUPACHI rounds' clock.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

const (
	externalIDTTLSeconds = 48 * 60 * 60 // covers the 24 hour maximum age with margin
	atsupachiRoundKey    = "wallet:lucifergaming:atsupachi:round:pending"
)

func userKey(username string) string { return "userinfo_" + username }
func externalIDKey(player, betNo string) string {
	return "wallet:lucifergaming:settle:extid:" + player + ":" + betNo
}
func roundMember(player, round string) string { return player + "|" + round }

// SetUserToken stores the session token of a launched player, in the legacy user-info record (JSON of the legacy user: name and token).
// The legacy gateway set no usable expiry on it (its TTL arithmetic multiplied by time.Second twice), so neither does this.
func (s *State) SetUserToken(ctx context.Context, username, token string) error {
	b, err := json.Marshal(map[string]any{"Name": username, "Token": token})
	if err != nil {
		return err
	}
	return s.rds.SetCtx(ctx, userKey(username), string(b))
}

// SetExternalID remembers the vendor's own id of a bet, which is the key its bet-record query wants (not our betId).
func (s *State) SetExternalID(ctx context.Context, player, betNo, externalID string) {
	if externalID == "" {
		return
	}
	if err := s.rds.SetexCtx(ctx, externalIDKey(player, betNo), externalID, externalIDTTLSeconds); err != nil {
		logx.WithContext(ctx).Infof("[cb|lucifergaming] storing the externalTransactionId failed (ignored): player=%s bet_no=%s: %v", player, betNo, err)
	}
}

// ExternalID is "" (no error) when no mapping was ever stored.
func (s *State) ExternalID(ctx context.Context, player, betNo string) (string, error) {
	v, err := s.rds.GetCtx(ctx, externalIDKey(player, betNo))
	if err != nil {
		return "", fmt.Errorf("reading the externalTransactionId mapping: %w", err)
	}
	return v, nil
}

// TouchRound records or refreshes an ATSUPACHI round's last-bet time. ATSUPACHI never sends a result for a lost bet and its bet-record
// query never resolves one, so time is the only signal: a round with no new bet for an hour is declared lost by the sweeper. A plain
// ZADD (not NX) on every new bet overwrites the score, which is exactly "another bet restarts the countdown".
func (s *State) TouchRound(ctx context.Context, player, round string) error {
	if player == "" || round == "" {
		return errors.New("player and round are required")
	}
	_, err := s.rds.ZaddCtx(ctx, atsupachiRoundKey, nowMs(), roundMember(player, round))
	return err
}

// RemoveRound clears a round once it is fully resolved.
func (s *State) RemoveRound(ctx context.Context, player, round string) error {
	_, err := s.rds.ZremCtx(ctx, atsupachiRoundKey, roundMember(player, round))
	return err
}

// RoundActivity is a round's last-bet time (ms); ok is false when the round is not tracked.
func (s *State) RoundActivity(ctx context.Context, player, round string) (ms int64, ok bool, err error) {
	score, err := s.rds.ZscoreCtx(ctx, atsupachiRoundKey, roundMember(player, round))
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return score, true, nil
}

// StaleRound is a tracked ATSUPACHI round.
type StaleRound struct{ Player, Round string }

// StaleRounds are the rounds whose last bet was placed before olderThanMs.
func (s *State) StaleRounds(ctx context.Context, olderThanMs int64, limit int) ([]StaleRound, error) {
	pairs, err := s.rds.ZrangebyscoreWithScoresAndLimitCtx(ctx, atsupachiRoundKey, 0, olderThanMs, 0, limit)
	if err != nil {
		return nil, err
	}
	var out []StaleRound
	for _, p := range pairs {
		if player, round, ok := strings.Cut(p.Key, "|"); ok {
			out = append(out, StaleRound{player, round})
		}
	}
	return out, nil
}

// ---- bet record -----------------------------------------------------------------------------------

// Record is one bet's current settlement status, as Get Bet Records returns it (POST /api/v1/transaction/betrecord). Amounts are
// decimal currency units.
type Record struct {
	Status                int     `json:"status"` // 0 unsettled, 1 settled, 2 cancelled, 3 refunded
	BetID                 string  `json:"betId"`
	ExternalTransactionID string  `json:"externalTransactionId"`
	RoundID               string  `json:"roundId"`
	CurrencyCode          string  `json:"currencyCode"`
	Username              string  `json:"username"`
	GameCode              string  `json:"gameCode"`
	ProviderCode          string  `json:"providerCode"`
	BetAmount             float64 `json:"betAmount"`
	WinAmount             float64 `json:"winAmount"`
	WinLoss               float64 `json:"winLoss"`
	JackpotAmount         float64 `json:"jackpotAmount"`
	RefundAmount          float64 `json:"refundAmount"`
	ProviderBetTime       int64   `json:"providerBetTime"`
	ProviderSettleTime    int64   `json:"providerSettleTime"`
}

const (
	RecordUnsettled = 0
	RecordSettled   = 1
	RecordCancelled = 2
	RecordRefunded  = 3
)

// Client calls LuciferGaming's operator API.
type Client struct {
	cfg  *vendorcfg.Store
	http call.HTTPDoer
}

func NewClient(cfg *vendorcfg.Store, h call.HTTPDoer) *Client { return &Client{cfg: cfg, http: h} }

// post signs the raw body (X-Signature is the HMAC of exactly the bytes sent) and posts it.
func (c *Client) post(ctx context.Context, cfg Config, path string, body []byte) (int, []byte, error) {
	return call.PostJSON(ctx, c.http, cfg.ApiURL+path, body, map[string]string{"X-API-Key": cfg.ApiKey, "X-Signature": Sign(body, cfg.ApiSecret)})
}

// BetRecord asks for one bet's settlement status. There is no listing feed for this vendor: the sweeper asks once per pending bet.
func (c *Client) BetRecord(ctx context.Context, betID string) (*Record, error) {
	cfg, err := vendorcfg.Load[Config](ctx, c.cfg, Code)
	if err != nil {
		return nil, err
	}
	body, _ := json.Marshal(map[string]string{"uuid": newUUID(), "bet_id": betID})
	_, raw, err := c.post(ctx, cfg, "/api/v1/transaction/betrecord", body)
	if err != nil {
		return nil, fmt.Errorf("betrecord request failed: %w", err)
	}
	var resp struct {
		Uuid    string `json:"uuid"`
		Status  string `json:"status"`
		Message string `json:"message"`
		Data    Record `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("betrecord response parse failed: %w body=%s", err, string(raw))
	}
	if resp.Status != "SC_OK" {
		return nil, fmt.Errorf("betrecord status=%s message=%s", resp.Status, resp.Message)
	}
	return &resp.Data, nil
}

// ---- launch ---------------------------------------------------------------------------------------

type Catalog interface {
	Lang(ctx context.Context, venCode, lang, fallback string) string
	Device(ctx context.Context, venCode, device, fallback string) string
	ValidateGame(ctx context.Context, venKey string) error
}

type Currencies interface {
	VendorCurrencies(ctx context.Context, venCode string) []string
}

// Balances reads the player's balance (the launch sends it to the vendor).
type Balances interface {
	Balance(ctx context.Context, username string) (float64, error)
}

type Launcher struct {
	cfg      *vendorcfg.Store
	catalog  Catalog
	cur      Currencies
	balances Balances
	state    *State
	http     call.HTTPDoer
}

func NewLauncher(cfg *vendorcfg.Store, c Catalog, cur Currencies, b Balances, st *State, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, catalog: c, cur: cur, balances: b, state: st, http: h}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"data"` // the game redirect URL
	Token    string `json:"token,omitempty"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return r.Token }

type loginReq struct {
	Uuid         string  `json:"uuid"`
	Username     string  `json:"username"`
	ProviderCode string  `json:"providerCode"`
	GameCode     string  `json:"gameCode"`
	Language     string  `json:"language"`
	Platform     string  `json:"platform"`
	Currency     string  `json:"currency"`
	LobbyURL     string  `json:"lobbyUrl"`
	IPAddress    string  `json:"ipAddress"`
	Balance      float64 `json:"balance"`
	DemoMode     bool    `json:"demoMode"`
}

type loginRsp struct {
	Status string `json:"status"`
	Uuid   string `json:"uuid"`
	Data   struct {
		GameURL string `json:"gameUrl"`
		Token   string `json:"token"`
	} `json:"data"`
}

// Launch asks the vendor for the game URL (signed over the request as it marshals) and stores the session token that comes back.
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
	ccy := currency.Normalize("USD")
	if vc := l.cur.VendorCurrencies(ctx, Code); len(vc) > 0 && currency.Normalize(p.Currency) != "" {
		if ccy, err = currency.Resolve(vc, p.Currency); err != nil {
			return nil, fmt.Errorf("lucifergaming: %w", err)
		}
	}
	// the legacy code reads the device mapping of DBLIVE here (a copy and paste slip it kept)
	device := l.catalog.Device(ctx, "DBLIVE", strconv.Itoa(p.DeviceType), "web")
	lang := l.catalog.Lang(ctx, Code, p.Language, "en")

	bal, err := l.balances.Balance(ctx, p.Username)
	if err != nil {
		return nil, fmt.Errorf("failed to get balance for %s: %w", p.Username, err)
	}
	body, _ := json.Marshal(loginReq{
		Uuid: newUUID(), Username: p.Username, ProviderCode: strings.ToLower(strings.TrimPrefix(p.VenCode, ParentVenCode)), GameCode: p.GameVenKey,
		Language: lang, Platform: device, Currency: ccy, LobbyURL: p.BackUrl, IPAddress: p.Ip, Balance: bal, DemoMode: false,
	})
	status, raw, err := call.PostJSON(ctx, l.http, cfg.ApiURL+"/api/v1/game/url", body, map[string]string{"X-API-Key": cfg.ApiKey, "X-Signature": Sign(body, cfg.ApiSecret)})
	if err != nil {
		return nil, err
	}
	var r loginRsp
	if len(raw) > 0 {
		if perr := json.Unmarshal(raw, &r); perr != nil {
			logx.WithContext(ctx).Errorf("[login|lucifergaming|u=%s] cannot parse the vendor answer: %v body=%s", p.Username, perr, string(raw))
		}
	}
	if status >= 300 {
		return nil, fmt.Errorf("vendor error: http %d status=%s", status, r.Status)
	}
	if r.Status != "SC_OK" {
		return nil, errors.New(r.Status)
	}
	if err := l.state.SetUserToken(ctx, p.Username, r.Data.Token); err != nil {
		logx.WithContext(ctx).Errorf("[login|lucifergaming|u=%s] storing the session token failed: %v", p.Username, err)
	}
	return Rsp{Username: p.Username, GameUrl: r.Data.GameURL}, nil
}

func nowMs() int64 { return time.Now().UnixMilli() }
