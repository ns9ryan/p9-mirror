package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetVendorLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetVendorLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetVendorLogic {
	return &GetVendorLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetVendor 获取游戏厂商
func (l *GetVendorLogic) GetVendor(in *vendorgame.Empty) (*vendorgame.GetVendorResponse, error) {
	return l.svcCtx.HQSync.GetVendor(l.ctx, in), nil
}
