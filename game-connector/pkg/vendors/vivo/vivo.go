// Package vivo is the Vivo Gaming (VGS) vendor: game launch, the request parameters and the XML / JSON answers of its callbacks,
// the MD5 hash they carry, and the Redis state they use (launch tokens, game sessions, rounds). Its wallet callbacks are in
// internal/logic/vivo.
package vivo

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

const Code = "VIVO"

// Config is t_vendor_config.settings for Vivo (same keys as the legacy gateway). HashKey is the shared MD5 hash key, BaseAPIURL
// the game launch host.
type Config struct {
	BaseAPIURL string `json:"base_api_url"`
	OperatorID int    `json:"operator_id"`
	ServerID   int    `json:"server_id"`
	HashKey    string `json:"hash_key"`
}

func (c *Config) Validate() error { return nil }

// ---- request parameters ---------------------------------------------------------------------------

// Params are a request's parameters. Vivo parameter names are case-insensitive, so the values are kept under lower-cased names
// while the original spelling and order are kept for the echo in the answer.
type Params struct {
	keys []string          // the names as sent, in arrival order
	vals map[string]string // lower-cased name -> value
}

// NewParams is an empty set.
func NewParams() *Params { return &Params{vals: map[string]string{}} }

func (p *Params) set(k, v string) {
	lk := strings.ToLower(k)
	if _, dup := p.vals[lk]; dup {
		return
	}
	p.keys = append(p.keys, k)
	p.vals[lk] = v
}

// Get is the value of a parameter, whatever the case of its name.
func (p *Params) Get(name string) string { return p.vals[strings.ToLower(name)] }

// Values is every parameter by lower-cased name (for the audit trail).
func (p *Params) Values() map[string]string { return p.vals }

// ParseParams reads a request: a GET carries them in the query string; a POST in a JSON object (numbers keep their literal text,
// so the hash is computed over exactly what Vivo sent) or a form body.
func ParseParams(method, rawQuery string, body []byte) (*Params, error) {
	p := NewParams()
	if method == http.MethodGet {
		for _, kv := range strings.Split(rawQuery, "&") {
			if kv == "" {
				continue
			}
			k, v, _ := strings.Cut(kv, "=")
			uk, err := url.QueryUnescape(k)
			if err != nil {
				return nil, err
			}
			uv, err := url.QueryUnescape(v)
			if err != nil {
				return nil, err
			}
			p.set(uk, uv)
		}
		return p, nil
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		var raw map[string]any
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		for k, v := range raw {
			switch t := v.(type) {
			case nil:
				p.set(k, "")
			case string:
				p.set(k, t)
			case json.Number:
				p.set(k, t.String())
			case bool:
				p.set(k, strconv.FormatBool(t))
			default:
				p.set(k, fmt.Sprint(t))
			}
		}
		return p, nil
	}
	form, err := url.ParseQuery(string(trimmed))
	if err != nil {
		return nil, err
	}
	for k, vs := range form {
		if len(vs) > 0 {
			p.set(k, vs[0])
		}
	}
	return p, nil
}

// HashOK verifies Vivo's MD5 hash: md5(field1 + field2 + ... + hashKey), the values exactly as received, a missing optional value
// contributing nothing. It fails closed when no hash key is configured.
func HashOK(p *Params, hashKey string, fields ...string) bool {
	if hashKey == "" {
		return false
	}
	var sb strings.Builder
	for _, f := range fields {
		sb.WriteString(p.Get(f))
	}
	sb.WriteString(hashKey)
	sum := md5.Sum([]byte(sb.String()))
	got := strings.ToLower(strings.TrimSpace(p.Get("hash")))
	return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(got)) == 1
}

// ---- answers --------------------------------------------------------------------------------------

// Field is one entry of the RESPONSE. K is camelCase (the JSON key); the XML tag is upper-cased.
type Field struct {
	K   string
	V   string
	Num bool // a JSON number
}

func Str(k, v string) Field { return Field{K: k, V: v} }

// Money is an amount with Vivo's 2-digit precision.
func Money(k string, v float64) Field { return Field{K: k, V: fmt.Sprintf("%.2f", v), Num: true} }

func Int(k string, v int64) Field { return Field{K: k, V: strconv.FormatInt(v, 10), Num: true} }

// Reply is an answer: RESULT OK or FAILED, and its fields.
type Reply struct {
	Result string
	Fields []Field
}

// OK answers RESULT=OK.
func OK(fields ...Field) Reply { return Reply{Result: "OK", Fields: fields} }

// Fail answers RESULT=FAILED with a code. codeAsString picks the JSON type of "code": the spec has strings for Authenticate and
// GetBalance and integers for ChangeBalance and GetStatus.
func Fail(code int, codeAsString bool) Reply {
	return Reply{Result: "FAILED", Fields: []Field{{K: "code", V: strconv.Itoa(code), Num: !codeAsString}}}
}

func nowStr() string { return time.Now().UTC().Format("02 Jan 2006 15:04:05") }

// Write answers a request: the XML VGSSYSTEM envelope for a GET, JSON for a POST. The request parameters are echoed back, as the
// spec shows.
func Write(w http.ResponseWriter, method string, p *Params, r Reply) {
	if p == nil {
		p = NewParams()
	}
	if method == http.MethodGet {
		var b bytes.Buffer
		b.WriteString("<VGSSYSTEM><REQUEST>")
		for _, k := range p.keys {
			writeXMLTag(&b, strings.ToUpper(k), p.vals[strings.ToLower(k)])
		}
		b.WriteString("</REQUEST>")
		writeXMLTag(&b, "TIME", nowStr())
		b.WriteString("<RESPONSE>")
		writeXMLTag(&b, "RESULT", r.Result)
		for _, f := range r.Fields {
			writeXMLTag(&b, strings.ToUpper(f.K), f.V)
		}
		b.WriteString("</RESPONSE></VGSSYSTEM>")
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b.Bytes())
		return
	}
	out := make(map[string]any, len(p.keys)+len(r.Fields)+2)
	for _, k := range p.keys {
		out[k] = p.vals[strings.ToLower(k)]
	}
	out["time"] = nowStr()
	out["result"] = r.Result
	for _, f := range r.Fields {
		if f.Num {
			out[f.K] = json.Number(f.V)
		} else {
			out[f.K] = f.V
		}
	}
	b, _ := json.Marshal(out)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func writeXMLTag(b *bytes.Buffer, tag, val string) {
	b.WriteByte('<')
	b.WriteString(tag)
	b.WriteByte('>')
	_ = xml.EscapeText(b, []byte(val))
	b.WriteString("</")
	b.WriteString(tag)
	b.WriteByte('>')
}

// ---- state ----------------------------------------------------------------------------------------

const (
	tokenTTL   = 2 * 60 * 60  // seconds
	sessionTTL = 12 * 60 * 60 // seconds
	roundTTL   = 48 * 60 * 60 // seconds
)

// UserInfo identifies the player behind a launch token or a game session.
type UserInfo struct {
	UserID string `json:"user_id"` // our numeric user id (sent to Vivo as USERID)
	Name   string `json:"name"`    // the wallet account name, for example user123
	// A lobby token can be used for several game activations; a direct-table token is single use.
	Lobby bool `json:"lobby"`
}

// Round tracks one Vivo game round on one table. The wallet order is keyed by the first BET (Head); later BETs of the round are
// appended onto it.
type Round struct {
	Head        string             `json:"head"`         // the transactionId of the first BET = the wallet order key
	GameID      string             `json:"game_id"`      // the game id the t_game.ven_key lookups use
	Total       float64            `json:"total"`        // the stake booked on the wallet order (all legs)
	Legs        map[string]float64 `json:"legs"`         // BET transactionId -> amount
	Canceled    map[string]bool    `json:"canceled"`     // BET transactionId -> refunded by CANCELED_BET
	CanceledAmt float64            `json:"canceled_amt"` // the sum of the refunded legs
	Settled     bool               `json:"settled"`
	Closed      bool               `json:"closed"` // the whole round canceled
	Paid        float64            `json:"paid"`
}

// State keeps the launch tokens (consumed by Authenticate), the game sessions (issued by Authenticate, echoed by Vivo as
// sessionId) and the rounds (so the BET legs, the WIN and CANCELED_BET map onto one wallet order), under the legacy keys.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

func tokenKey(token string) string    { return "vivo_token:" + token }
func sessionKey(sid string) string    { return "vivo_session:" + sid }
func roundKey(acct, rk string) string { return "vivo_round:" + acct + ":" + rk }

func (s *State) SaveToken(ctx context.Context, token string, info UserInfo) error {
	b, _ := json.Marshal(info)
	return s.rds.SetexCtx(ctx, tokenKey(token), string(b), tokenTTL)
}

// Token returns nil when the token is unknown or expired.
func (s *State) Token(ctx context.Context, token string) (*UserInfo, error) {
	return s.info(ctx, tokenKey(token), 0)
}

func (s *State) RemoveToken(ctx context.Context, token string) error {
	_, err := s.rds.DelCtx(ctx, tokenKey(token))
	return err
}

func (s *State) SaveSession(ctx context.Context, sid string, info UserInfo) error {
	b, _ := json.Marshal(info)
	return s.rds.SetexCtx(ctx, sessionKey(sid), string(b), sessionTTL)
}

// Session returns nil when the session is unknown or expired, and slides its life on a hit.
func (s *State) Session(ctx context.Context, sid string) (*UserInfo, error) {
	return s.info(ctx, sessionKey(sid), sessionTTL)
}

func (s *State) info(ctx context.Context, key string, touch int) (*UserInfo, error) {
	v, err := s.rds.GetCtx(ctx, key)
	if err != nil {
		return nil, err
	}
	if v == "" {
		return nil, nil
	}
	var info UserInfo
	if err := json.Unmarshal([]byte(v), &info); err != nil {
		return nil, err
	}
	if touch > 0 {
		_ = s.rds.ExpireCtx(ctx, key, touch)
	}
	return &info, nil
}

// Round returns nil when no BET has been booked for the round yet.
func (s *State) Round(ctx context.Context, acct, rk string) (*Round, error) {
	v, err := s.rds.GetCtx(ctx, roundKey(acct, rk))
	if err != nil {
		return nil, err
	}
	if v == "" {
		return nil, nil
	}
	var r Round
	if err := json.Unmarshal([]byte(v), &r); err != nil {
		return nil, err
	}
	if r.Legs == nil {
		r.Legs = map[string]float64{}
	}
	if r.Canceled == nil {
		r.Canceled = map[string]bool{}
	}
	return &r, nil
}

func (s *State) SaveRound(ctx context.Context, acct, rk string, r *Round) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.rds.SetexCtx(ctx, roundKey(acct, rk), string(b), roundTTL)
}

// ---- launch ---------------------------------------------------------------------------------------

const lobbyApp = "lobby"

type Launcher struct {
	cfg   *vendorcfg.Store
	state *State
}

func NewLauncher(cfg *vendorcfg.Store, s *State) *Launcher { return &Launcher{cfg: cfg, state: s} }

// Rsp is the login "info" payload (same JSON as the legacy gateway).
type Rsp struct {
	Username string `json:"username"`
	GameUrl  string `json:"game_url"`
}

func (r Rsp) GameURL() string     { return r.GameUrl }
func (r Rsp) AccessToken() string { return "" }

// Launch builds the launch url. Vivo has no "get launch url" call: the player's browser opens
// {base_api_url}?token=...&operatorID=...&serverID=...&application=..., and Vivo then calls Authenticate with the token.
// game_ven_key is the Vivo application (roulette, baccarat, blackjack, ... or "lobby", also when empty); table_id is the Vivo
// tableID, required for every application but the lobby.
func (l *Launcher) Launch(ctx context.Context, req launch.Request) (any, error) {
	p := req.Param
	cfg, err := vendorcfg.Load[Config](ctx, l.cfg, Code)
	if err != nil {
		return nil, err
	}
	switch {
	case cfg.BaseAPIURL == "":
		return nil, errors.New("vivo: base_api_url not configured")
	case cfg.OperatorID == 0:
		return nil, errors.New("vivo: operator_id not configured")
	case cfg.ServerID == 0:
		return nil, errors.New("vivo: server_id not configured")
	case p.UserId == "":
		return nil, errors.New("vivo: user_id missing")
	}
	if _, err := strconv.ParseInt(p.UserId, 10, 64); err != nil {
		return nil, fmt.Errorf("vivo: user_id must be numeric: %w", err)
	}
	app := strings.ToLower(strings.TrimSpace(p.GameVenKey))
	if app == "" {
		app = lobbyApp
	}
	tableID := strings.TrimSpace(p.TableId)
	if app != lobbyApp && tableID == "" {
		return nil, fmt.Errorf("vivo: table_id required for application %q", app)
	}
	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return nil, fmt.Errorf("vivo: generate token: %w", err)
	}
	token := hex.EncodeToString(nb) // Vivo allows up to 50 characters of [A-Za-z0-9_-|]
	if err := l.state.SaveToken(ctx, token, UserInfo{UserID: p.UserId, Name: p.Username, Lobby: app == lobbyApp}); err != nil {
		return nil, fmt.Errorf("vivo: save token: %w", err)
	}
	lang := strings.ToUpper(p.Language)
	if len(lang) < 2 {
		lang = "EN"
	} else {
		lang = lang[:2]
	}
	q := url.Values{}
	q.Set("token", token)
	q.Set("operatorID", strconv.Itoa(cfg.OperatorID))
	q.Set("serverID", strconv.Itoa(cfg.ServerID))
	q.Set("language", lang)
	q.Set("application", app)
	if app == lobbyApp {
		q.Set("lobbyactivation", "true") // a lobby token is used again for each game activation
	} else {
		q.Set("tableID", tableID)
	}
	sep := "?"
	if strings.Contains(cfg.BaseAPIURL, "?") {
		sep = "&"
	}
	return Rsp{Username: p.Username, GameUrl: cfg.BaseAPIURL + sep + q.Encode()}, nil
}

// NewSessionID is a 32-character hex id for a game session.
func NewSessionID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
