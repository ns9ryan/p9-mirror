package gameuserservicelogic

import (
	"context"
	"net"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/gatewayuser"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/peer"
)

type LoginGameLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewLoginGameLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginGameLogic {
	return &LoginGameLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// LoginGame launches a game for a player and returns the URL to open. As before, a business failure is a reply
// with a code, not a gRPC error.
func (l *LoginGameLogic) LoginGame(in *gatewayuser.LoginGameRequest) (*gatewayuser.LoginGameReply, error) {
	if in == nil || in.Param == nil {
		return &gatewayuser.LoginGameReply{Code: launch.RPCParam, Message: "request params must not be empty"}, nil
	}
	p := in.Param
	r := l.svcCtx.Launch.LoginRPC(l.ctx, launch.Param{
		VenCode: p.VenCode, UserId: p.UserId, Username: p.Username, Currency: p.Currency, DeviceType: int(p.DeviceType),
		Language: p.Language, Token: p.Token, GameId: p.GameId, TableId: p.TableId, GameVenKey: p.GameVenKey, BackUrl: p.BackUrl, Ip: p.Ip,
	}, peerIP(l.ctx))

	reply := &gatewayuser.LoginGameReply{Code: r.Code, Message: r.Message}
	if r.Code == launch.RPCSuccess {
		reply.Data = &gatewayuser.LoginGameData{Username: r.Username, GameUrl: r.GameURL, Token: r.Token}
	}
	return reply, nil
}

// peerIP is the caller's address as the gRPC server sees it ("" when unknown).
func peerIP(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok || p.Addr == nil {
		return ""
	}
	if tcp, ok := p.Addr.(*net.TCPAddr); ok {
		return tcp.IP.String()
	}
	if host, _, err := net.SplitHostPort(p.Addr.String()); err == nil {
		return host
	}
	return ""
}
