package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetVendorDeletedLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetVendorDeletedLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetVendorDeletedLogic {
	return &GetVendorDeletedLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetVendorDeleted 获取已删除游戏厂商
func (l *GetVendorDeletedLogic) GetVendorDeleted(in *vendorgame.Empty) (*vendorgame.GetVendorDeletedResponse, error) {
	return l.svcCtx.HQSync.GetVendorDeleted(l.ctx, in), nil
}
