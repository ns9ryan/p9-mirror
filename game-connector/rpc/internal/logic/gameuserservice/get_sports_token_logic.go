package gameuserservicelogic

import (
	"context"
	"strconv"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
	"oa.98ent.com/p9/game-connector/pkg/vendors/betby"
	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/gatewayuser"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetSportsTokenLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetSportsTokenLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetSportsTokenLogic {
	return &GetSportsTokenLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetSportsToken returns a sportsbook token. The caller (game-user-service) has already checked the player and
// their country; this only signs the token.
func (l *GetSportsTokenLogic) GetSportsToken(in *gatewayuser.SportsTokenRequest) (*gatewayuser.SportsTokenReply, error) {
	if in.GetVenCode() != betby.Code {
		return &gatewayuser.SportsTokenReply{Code: launch.RPCUnsupported, Message: "Unsupported game companies: " + in.GetVenCode()}, nil
	}
	if id, err := strconv.ParseInt(in.GetUserId(), 10, 64); err != nil || id <= 0 {
		return &gatewayuser.SportsTokenReply{Code: launch.RPCParam, Message: "user_id must be a positive number"}, nil
	}
	token, brand, err := l.svcCtx.SportsToken(l.ctx, in.GetUserId())
	if err != nil {
		return &gatewayuser.SportsTokenReply{Code: launch.RPCInternal, Message: "Betby Game Login Error: " + err.Error()}, nil
	}
	return &gatewayuser.SportsTokenReply{Code: launch.RPCSuccess, Message: "success", Token: token, BrandId: brand}, nil
}
