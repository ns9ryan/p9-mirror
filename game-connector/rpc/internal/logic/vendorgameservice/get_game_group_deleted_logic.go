package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameGroupDeletedLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameGroupDeletedLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameGroupDeletedLogic {
	return &GetGameGroupDeletedLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetGameGroupDeleted 获取已删除游戏组
func (l *GetGameGroupDeletedLogic) GetGameGroupDeleted(in *vendorgame.Empty) (*vendorgame.GetGameGroupDeletedResponse, error) {
	return l.svcCtx.HQSync.GetGameGroupDeleted(l.ctx, in), nil
}
