package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetChannelLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetChannelLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetChannelLogic {
	return &GetChannelLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetChannel 获取游戏渠道
func (l *GetChannelLogic) GetChannel(in *vendorgame.Empty) (*vendorgame.GetChannelResponse, error) {
	return l.svcCtx.HQSync.GetChannel(l.ctx, in), nil
}
