package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetChannelDeletedLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetChannelDeletedLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetChannelDeletedLogic {
	return &GetChannelDeletedLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetChannelDeleted 获取已删除游戏渠道
func (l *GetChannelDeletedLogic) GetChannelDeleted(in *vendorgame.Empty) (*vendorgame.GetChannelDeletedResponse, error) {
	return l.svcCtx.HQSync.GetChannelDeleted(l.ctx, in), nil
}
