package launch

import (
	"context"
	"errors"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
)

// The gRPC login (user.GameUserService.LoginGame, used by game-user-service) is a second entry to the
// same vendors with its own rules, kept from the legacy server: first-match alias rules (HTTP applies
// its rules one after another), its own reply codes, and the vendor's error text in the reply.

// Reply codes of the gRPC login (user.LoginErrorCode).
const (
	RPCSuccess     = 1
	RPCParam       = 10001
	RPCUnsupported = 10002
	RPCInternal    = 10003
)

// Launched is implemented by a launcher's result so a transport that does not know the vendor's own
// response type (the gRPC login) can still read the game URL and the access token from it.
type Launched interface {
	GameURL() string
	AccessToken() string // "" when the vendor has no token
}

// RPCReply is the outcome of a gRPC login.
type RPCReply struct {
	Code     int64
	Message  string
	Username string
	GameURL  string
	Token    string
}

// rpcAliasRules are tried in order and the first match wins.
var rpcAliasRules = []aliasRule{
	{"ZHIFENG", "ZHIFENG"},
	{"LG", "LUCIFERGAMING"},
	{"HEIBAO", "HEIBAO"},
	{"AWC", "AWC"},
	{"TOP10", "TOP10"},
	{"S90WC", "WHITECLIFF"},
	{"TCG", "TCG"},
	{"568WIN", "568WIN"},
	{"SOFTSWISS", "SOFTSWISS"},
	{"BETCORE", "BETCORE"},
	{"SABA", "SABA"},
}

// ResolveRPC applies the gRPC alias rules: the first rule whose text the code contains wins.
func ResolveRPC(raw string) string {
	for _, r := range rpcAliasRules {
		if strings.Contains(raw, r.contains) {
			return r.code
		}
	}
	return raw
}

func rpcFail(code int64, msg string) RPCReply { return RPCReply{Code: code, Message: msg} }

// LoginRPC runs the gRPC login. peerIP is the caller's address as seen by the gRPC server.
func (s *Service) LoginRPC(ctx context.Context, p Param, peerIP string) RPCReply {
	lg := logx.WithContext(ctx)
	if p.UserId == "" {
		lg.Errorf("LoginGame: user_id is nil")
		return rpcFail(RPCParam, "user_id must not be empty")
	}
	if peerIP != "" {
		p.Ip = peerIP
	}
	tag := strings.ToLower(p.VenCode)
	if strings.TrimSpace(p.VenCode) == "" {
		lg.Errorf("LoginGame missing game company")
		return rpcFail(RPCParam, "Game company parameters cannot be empty")
	}
	if p.DeviceType == 0 {
		lg.Errorf("LoginGame missing device_type")
		return rpcFail(RPCParam, "Device type cannot be empty")
	}
	if p.DeviceType < 1 || p.DeviceType > 8 {
		lg.Errorf("LoginGame invalid device_type: %d", p.DeviceType)
		return rpcFail(RPCParam, "Device type must be 1(PC), 2(Mobile), or 3(Tablet)")
	}
	if f := s.loadPlayer(ctx, lg, tag, &p); f != nil {
		return rpcFail(RPCParam, f.Msg)
	}

	code := ResolveRPC(p.VenCode)
	e, ok := s.byCode[code]
	if !ok {
		lg.Errorf("LoginGame unsupported game company: %s", code)
		return rpcFail(RPCUnsupported, "Unsupported game companies: "+code)
	}
	info, err := e.l.Launch(ctx, Request{Action: 1, Param: p})
	if err != nil {
		var pe *ParamError
		if errors.As(err, &pe) {
			return rpcFail(RPCParam, pe.Msg)
		}
		lg.Errorf("[login|%s|u=%s] %s service error: %v", strings.ToLower(code), p.UserId, e.name, err)
		return rpcFail(RPCInternal, e.name+" Game Login Error: "+err.Error())
	}
	out := RPCReply{Code: RPCSuccess, Message: "success", Username: p.Username}
	if l, ok := info.(Launched); ok {
		out.GameURL, out.Token = l.GameURL(), l.AccessToken()
	}
	return out
}
