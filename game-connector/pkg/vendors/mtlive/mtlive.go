// Package mtlive is the MT Live (MT 真人) vendor: game launch, the DES-CBC encryption its calls use in both directions, and the
// Redis state of a round's bets (the legs the valid bet is worked out from). Its wallet callbacks are in internal/logic/mtlive.
package mtlive

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/des"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/call"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

const Code = "MTLIVE"

// Config is t_vendor_config.settings for MT Live (same keys as the legacy gateway).
type Config struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	DesKey       string `json:"des_key"` // the 8-byte DES-CBC key
	DesIV        string `json:"des_iv"`  // the 8-byte DES-CBC iv
	BaseAPIURL   string `json:"base_api_url"`
	SystemCode   string `json:"system_code"` // sent in the request bodies
	WebId        string `json:"web_id"`      // sent in the request bodies
}

func (c *Config) Validate() error { return nil }

func pkcs5Pad(data []byte, blockSize int) []byte {
	padding := blockSize - len(data)%blockSize
	return append(data, bytes.Repeat([]byte{byte(padding)}, padding)...)
}

func pkcs5Unpad(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty data")
	}
	padding := int(data[len(data)-1])
	if padding == 0 || padding > des.BlockSize {
		return nil, fmt.Errorf("invalid padding size %d", padding)
	}
	return data[:len(data)-padding], nil
}

// Encrypt is DES-CBC with PKCS5 padding, as base64.
func Encrypt(key, iv string, plaintext []byte) (string, error) {
	block, err := des.NewCipher([]byte(key))
	if err != nil {
		return "", fmt.Errorf("des cipher: %w", err)
	}
	if len(iv) != des.BlockSize {
		return "", errors.New("des iv must be 8 bytes")
	}
	padded := pkcs5Pad(plaintext, des.BlockSize)
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(iv)).CryptBlocks(out, padded)
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt reverses Encrypt.
func Decrypt(key, iv, encBase64 string) ([]byte, error) {
	ct, err := base64.StdEncoding.DecodeString(encBase64)
	if err != nil {
		return nil, fmt.Errorf("base64 decode: %w", err)
	}
	block, err := des.NewCipher([]byte(key))
	if err != nil {
		return nil, fmt.Errorf("des cipher: %w", err)
	}
	if len(iv) != des.BlockSize {
		return nil, errors.New("des iv must be 8 bytes")
	}
	if len(ct) == 0 || len(ct)%des.BlockSize != 0 {
		return nil, errors.New("ciphertext length not multiple of block size")
	}
	out := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, []byte(iv)).CryptBlocks(out, ct)
	return pkcs5Unpad(out)
}

// ---- round state ----------------------------------------------------------------------------------

// flushGraceMs is how long after the latest leg of a round the round is due for the valid bet to be worked out. Every bet,
// result and cancel pushes the deadline this far out, so a round is due only once it stops changing.
const flushGraceMs = 15_000

const roundTTLSeconds = 72 * 60 * 60

// Leg is one bet of a round. MT sends a Bet and a BetResult per bet, but valid_money is a signed per-bet figure: the true
// valid bet of a round is only the sum of its legs, taken as an absolute value per market. ConfirmValid is write-once, so the
// legs are kept and the valid bet confirmed once the whole round is in.
type Leg struct {
	Bet       float64 `json:"bet"`  // order_money
	Valid     float64 `json:"vm"`   // the signed valid_money of the result
	Game      string  `json:"game"` // the leg's game key (the table code)
	Play      string  `json:"pc"`   // the play code of the bet, to tell which bets hedge each other
	Settled   bool    `json:"st"`   // a result (or a cancel) came
	Void      bool    `json:"vd"`   // cancelled: not part of the valid bet
	Applied   float64 `json:"ap"`   // the amount last confirmed
	Confirmed bool    `json:"cf"`   // the confirm of Applied succeeded
}

// Round is the state of one round.
type Round struct {
	FirstSeenMs int64           `json:"fs"`
	Legs        map[string]*Leg `json:"legs"` // bet_sn -> leg
}

// State keeps the rounds and the queue of the rounds due, under the legacy keys.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

func roundKey(player, round string) string {
	return "wallet:wallet:mtlive:round:" + player + ":" + round
}

// pendingKey is the queue of the rounds due: member player|round, score the due time in ms.
const pendingKey = "wallet:mtlive:vb_pending"

// Round returns the state of the round; an unknown one is empty.
func (s *State) Round(ctx context.Context, player, round string) *Round {
	v, err := s.rds.GetCtx(ctx, roundKey(player, round))
	if err != nil || v == "" {
		return &Round{Legs: map[string]*Leg{}}
	}
	var r Round
	if json.Unmarshal([]byte(v), &r) != nil || r.Legs == nil {
		return &Round{Legs: map[string]*Leg{}}
	}
	return &r
}

func (s *State) saveRound(ctx context.Context, player, round string, r *Round) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.rds.SetexCtx(ctx, roundKey(player, round), string(b), roundTTLSeconds)
}

// armFlush puts the round in the queue due at dueAtMs. Every new leg moves the deadline back, which is the debounce.
func (s *State) armFlush(ctx context.Context, player, round string, dueAtMs int64) error {
	if player == "" || round == "" {
		return errors.New("player and round are required")
	}
	_, err := s.rds.ZaddCtx(ctx, pendingKey, dueAtMs, player+"|"+round)
	return err
}

// RecordLeg upserts a leg into the round and pushes the round's due time out. Fields left zero in patch do not overwrite an
// existing leg, except Settled and Valid, which the result and cancel paths set on purpose.
func (s *State) RecordLeg(ctx context.Context, player, round, betSn string, patch *Leg) {
	r := s.Round(ctx, player, round)
	if r.FirstSeenMs == 0 {
		r.FirstSeenMs = time.Now().UnixMilli()
	}
	leg := r.Legs[betSn]
	if leg == nil {
		leg = &Leg{}
		r.Legs[betSn] = leg
	}
	if patch.Bet != 0 {
		leg.Bet = patch.Bet
	}
	if patch.Game != "" {
		leg.Game = patch.Game
	}
	if patch.Play != "" {
		leg.Play = patch.Play
	}
	if patch.Settled {
		leg.Settled = true
		leg.Valid = patch.Valid
	}
	if patch.Void {
		leg.Void = true
	}
	if err := s.saveRound(ctx, player, round, r); err != nil {
		logx.WithContext(ctx).Errorf("[cb|mtlive|u=%s|k=%s] save round failed: %v", player, round, err)
	}
	if err := s.armFlush(ctx, player, round, time.Now().UnixMilli()+flushGraceMs); err != nil {
		logx.WithContext(ctx).Errorf("[cb|mtlive|u=%s|k=%s] arm round flush failed: %v", player, round, err)
	}
}

// ---- launch ---------------------------------------------------------------------------------------

type Launcher struct {
	cfg  *vendorcfg.Store
	http call.HTTPDoer
	now  func() time.Time
}

func NewLauncher(cfg *vendorcfg.Store, h call.HTTPDoer) *Launcher {
	return &Launcher{cfg: cfg, http: h, now: time.Now}
}

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// mtResp is MT's response envelope; data is left raw, its shape depends on the call.
type mtResp struct {
	Code      string          `json:"code"`
	Message   string          `json:"message"`
	Timestamp json.Number     `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

// callMT encrypts the payload, signs it and posts it to <base_api_url>/api/sapphire/<apiPath>.
func (l *Launcher) callMT(ctx context.Context, cfg Config, apiPath string, payload any) (mtResp, error) {
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return mtResp{}, fmt.Errorf("mtlive: marshal payload failed: %w", err)
	}
	encMsg, err := Encrypt(cfg.DesKey, cfg.DesIV, payloadBytes)
	if err != nil {
		return mtResp{}, fmt.Errorf("mtlive: encrypt payload failed: %w", err)
	}
	timestamp := strconv.FormatInt(l.now().Unix(), 10)
	sum := md5.Sum([]byte(timestamp + cfg.ClientSecret + cfg.ClientID + encMsg))
	apisi := fmt.Sprintf("%x", sum)
	apiURL := strings.TrimRight(cfg.BaseAPIURL, "/") + "/api/sapphire/" + apiPath
	logx.WithContext(ctx).Infof("[login|mtlive] callMT request %s payload=%s", apiURL, payloadBytes)
	status, raw, err := call.Do(ctx, l.http, http.MethodPost, apiURL, []byte(url.Values{"msg": {encMsg}}.Encode()), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded", "APICI": cfg.ClientID, "APISI": apisi, "APITS": timestamp,
	})
	if err != nil {
		return mtResp{}, fmt.Errorf("mtlive: %s request failed: %w", apiPath, err)
	}
	logx.WithContext(ctx).Infof("[login|mtlive] callMT response %s status=%d body=%s", apiURL, status, raw)
	var resp mtResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		logx.WithContext(ctx).Errorf("[login|mtlive] unmarshal %s response failed: %v body=%s", apiPath, err, raw)
		return mtResp{}, fmt.Errorf("mtlive: parse response failed: %w", err)
	}
	return resp, nil
}

// ensureUser asks Player/CheckUser and, when the player does not exist yet, creates it with Player/CreateUser.
func (l *Launcher) ensureUser(ctx context.Context, cfg Config, p launch.Param) error {
	check, err := l.callMT(ctx, cfg, "Player/CheckUser", map[string]string{"system_code": cfg.SystemCode, "web_id": cfg.WebId, "user_id": p.UserId})
	if err != nil {
		return err
	}
	if check.Code == "00000" {
		var data struct {
			Result int `json:"result"` // 1 exists, 0 not found
		}
		if err := json.Unmarshal(check.Data, &data); err != nil {
			return fmt.Errorf("mtlive: parse CheckUser data failed: %w", err)
		}
		if data.Result == 1 {
			return nil
		}
	}
	userName := p.Username
	if userName == "" {
		userName = p.UserId
	}
	ccy := p.Currency
	if ccy == "" {
		ccy = "USD"
	}
	created, err := l.callMT(ctx, cfg, "Player/CreateUser", map[string]string{
		"system_code": cfg.SystemCode, "web_id": cfg.WebId, "user_id": p.UserId, "user_name": userName, "currency": ccy,
	})
	if err != nil {
		return err
	}
	if created.Code != "00000" {
		return fmt.Errorf("mtlive: CreateUser vendor error code=%s message=%s", created.Code, created.Message)
	}
	var data struct {
		Result int `json:"result"` // 1 success, 0 fail
	}
	if err := json.Unmarshal(created.Data, &data); err != nil {
		return fmt.Errorf("mtlive: parse CreateUser data failed: %w", err)
	}
	if data.Result != 1 {
		return fmt.Errorf("mtlive: CreateUser failed for user_id=%s", p.UserId)
	}
	return nil
}

// Launch makes sure the player exists on MT, then asks Player/GetURLToken for the game url. game_ven_key is the table code.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	switch {
	case cfg.ClientID == "" || cfg.ClientSecret == "":
		return nil, errors.New("mtlive: client_id / client_secret not configured")
	case cfg.DesKey == "" || cfg.DesIV == "":
		return nil, errors.New("mtlive: des_key / des_iv not configured")
	case cfg.BaseAPIURL == "":
		return nil, errors.New("mtlive: base_api_url not configured")
	}
	if err := l.ensureUser(ctx, cfg, p); err != nil {
		return nil, err
	}
	lang := p.Language
	if lang == "" {
		lang = "en-US"
	}
	mode := "pc"
	if p.DeviceType >= 2 {
		mode = "mb"
	}
	payload := map[string]string{"system_code": cfg.SystemCode, "web_id": cfg.WebId, "user_id": p.UserId, "language": lang, "mode": mode}
	if p.GameVenKey != "" {
		payload["game"] = p.GameVenKey
	}
	resp, err := l.callMT(ctx, cfg, "Player/GetURLToken", payload)
	if err != nil {
		return nil, err
	}
	if resp.Code != "00000" {
		return nil, fmt.Errorf("mtlive: vendor error code=%s message=%s", resp.Code, resp.Message)
	}
	var data struct {
		Token string `json:"token"`
		Url   string `json:"url"`
	}
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		return nil, fmt.Errorf("mtlive: parse GetURLToken data failed: %w", err)
	}
	if data.Url == "" {
		return nil, errors.New("mtlive: empty url in response")
	}
	return Rsp{Username: p.UserId, GameUrl: data.Url}, nil
}
