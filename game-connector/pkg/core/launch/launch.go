// Package launch is the game login/launch entry point shared by every vendor.
//
// Socket: Launcher (one implementation per vendor). Lamp: Service, which does the
// validation and error shaping once. Messages and codes are kept
// byte-identical to the legacy gateway's LoginGameV1 so clients see no change.
package launch

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
)

// Response codes (same values as the legacy gateway).
const (
	CodeSuccess   = 0
	CodeBodyBind  = 10001
	CodeParam     = 10002
	CodeLoginFail = 10003
)

// Param is the login request body's "param" object.
type Param struct {
	VenCode    string `json:"ven_code,omitempty"`
	UserId     string `json:"user_id"`
	Username   string `json:"username,omitempty"`
	Currency   string `json:"currency,omitempty"`
	DeviceType int    `json:"device_type,omitempty"`
	Language   string `json:"language"`
	Token      string `json:"token"`
	GameId     int64  `json:"game_id"`
	TableId    string `json:"table_id"`
	GameVenKey string `json:"game_ven_key,omitempty"`
	BackUrl    string `json:"back_url,omitempty"`
	Ip         string `json:"ip,omitempty"`
}

// Credential is the optional top-level "credential" object.
type Credential struct {
	Did   int64  `json:"did"`
	Mode  int    `json:"mode"`
	Pid   int    `json:"pid"`
	Uid   int64  `json:"uid"`
	Token string `json:"token"`
}

type Request struct {
	Action     uint64     `json:"action"`
	Param      Param      `json:"param"`
	Credential Credential `json:"credential"`
}

// Response is the legacy envelope. It is always sent with HTTP 200.
type Response struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Info any    `json:"info,omitempty"`
}

// Launcher is the socket: one per vendor.
type Launcher interface {
	Launch(ctx context.Context, req Request) (any, error)
}

// ParamError makes a Launcher's error come back as a CodeParam response with its text,
// instead of the generic "<Name> Game Login Error ".
type ParamError struct{ Msg string }

func (e *ParamError) Error() string { return e.Msg }

// CurrencyCache remembers the user's wallet currency for later wallet callbacks.
type CurrencyCache interface {
	SetUserCurrency(ctx context.Context, userID int64, currency string) error
}

type entry struct {
	name string // shown in "<name> Game Login Error "
	l    Launcher
}

// aliasRule rewrites a raw vendor code when it contains a substring. Rules run in
// order and each one sees the previous rule's output (legacy behavior, kept on purpose).
type aliasRule struct{ contains, code string }

var aliasRules = []aliasRule{
	{"ZHIFENG", "ZHIFENG"},
	{"LG", "LUCIFERGAMING"},
	{"BP", "HEIBAO"},
	{"AWC", "AWC"},
	{"TOP10", "TOP10"},
	{"TCG", "TCG"},
	{"SABA", "SABA"},
	{"BETCORE", "BETCORE"},
}

// Resolve applies the alias rules to a raw vendor code.
func Resolve(raw string) string {
	code := raw
	for _, r := range aliasRules {
		if strings.Contains(code, r.contains) {
			code = r.code
		}
	}
	return code
}

// Service validates a login request and dispatches it to the vendor's Launcher.
type Service struct {
	currency CurrencyCache
	byCode   map[string]entry
}

func New(currency CurrencyCache) *Service {
	return &Service{currency: currency, byCode: map[string]entry{}}
}

// Register plugs a vendor in. name is the display name used in error messages.
func (s *Service) Register(code, name string, l Launcher) {
	s.byCode[code] = entry{name: name, l: l}
}

func fail(code int, msg string) Response { return Response{Code: code, Msg: msg} }

// Login runs the full login flow. clientIP is the caller's address (legacy: ctx.ClientIP()).
func (s *Service) Login(ctx context.Context, req Request, clientIP string) Response {
	lg := logx.WithContext(ctx)
	p := &req.Param
	tag := strings.ToLower(p.VenCode)

	if strings.TrimSpace(p.VenCode) == "" {
		lg.Errorf("[login|u=%s] missing game company", p.UserId)
		return fail(CodeParam, "Game company parameters cannot be empty")
	}
	if strings.TrimSpace(p.UserId) == "" {
		lg.Errorf("[login|%s|u=%s] missing username", tag, p.UserId)
		return fail(CodeParam, "Status cannot be empty")
	}
	if p.DeviceType == 0 {
		lg.Errorf("[login|%s|u=%s] missing device_type", tag, p.UserId)
		return fail(CodeParam, "Device type cannot be empty")
	}
	if p.DeviceType < 1 || p.DeviceType > 8 {
		lg.Errorf("[login|%s|u=%s] invalid device_type: %d", tag, p.UserId, p.DeviceType)
		return fail(CodeParam, "Device type must be 1(PC), 2(Mobile), or 3(Tablet)")
	}
	p.Ip = clientIP

	if fail := s.loadPlayer(ctx, lg, tag, p); fail != nil {
		return *fail
	}

	code := Resolve(p.VenCode)
	e, ok := s.byCode[code]
	if !ok {
		lg.Errorf("[login|%s|u=%s] unsupported game company: %s", strings.ToLower(code), p.UserId, code)
		return fail(CodeParam, "Unsupported game companies\n: "+code)
	}
	lg.Infof("[login|%s|u=%s] processing request for company: %s, username: %s", strings.ToLower(code), p.UserId, code, p.Username)

	info, err := e.l.Launch(ctx, req)
	if err != nil {
		var pe *ParamError
		if errors.As(err, &pe) {
			return fail(CodeParam, pe.Msg)
		}
		lg.Errorf("[login|%s|u=%s] %s service error: %v", strings.ToLower(code), p.UserId, e.name, err)
		return fail(CodeLoginFail, e.name+" Game Login Error ")
	}
	return Response{Code: CodeSuccess, Msg: "success", Info: info}
}

// loadPlayer sets the platform account name and caches the wallet currency sent with the request. Both the
// HTTP and the gRPC login run it. It returns a failure to send, or nil.
// The gateway does NOT check that the player exists or may play: game-user-service does, before calling.
func (s *Service) loadPlayer(ctx context.Context, lg logx.Logger, tag string, p *Param) *Response {
	id, err := strconv.ParseInt(p.UserId, 10, 64)
	if err != nil || id <= 0 {
		lg.Errorf("[login|%s|u=%s] invalid user id", tag, p.UserId)
		r := fail(CodeParam, "Username not found")
		return &r
	}
	p.Username = fmt.Sprintf("user%d", id)
	if err := s.currency.SetUserCurrency(ctx, id, p.Currency); err != nil {
		lg.Errorf("[login|%s|u=%s] cache user currency failed: %v", tag, p.UserId, err)
	}
	return nil
}
