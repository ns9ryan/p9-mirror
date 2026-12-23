package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameGroupLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameGroupLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameGroupLogic {
	return &GetGameGroupLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetGameGroup 获取游戏组
func (l *GetGameGroupLogic) GetGameGroup(in *vendorgame.Empty) (*vendorgame.GetGameGroupResponse, error) {
	return l.svcCtx.HQSync.GetGameGroup(l.ctx, in), nil
}
