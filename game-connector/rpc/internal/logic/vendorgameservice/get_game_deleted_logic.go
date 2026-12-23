package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameDeletedLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameDeletedLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameDeletedLogic {
	return &GetGameDeletedLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetGameDeleted 获取已删除游戏列表
func (l *GetGameDeletedLogic) GetGameDeleted(in *vendorgame.GetGameRequest) (*vendorgame.GetGameDeletedResponse, error) {
	return l.svcCtx.HQSync.GetGameDeleted(l.ctx, in), nil
}
