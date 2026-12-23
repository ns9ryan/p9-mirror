package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameCategoryDeletedLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameCategoryDeletedLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameCategoryDeletedLogic {
	return &GetGameCategoryDeletedLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetGameCategoryDeleted 获取已删除游戏分类
func (l *GetGameCategoryDeletedLogic) GetGameCategoryDeleted(in *vendorgame.Empty) (*vendorgame.GetGameCategoryDeletedResponse, error) {
	return l.svcCtx.HQSync.GetGameCategoryDeleted(l.ctx, in), nil
}
