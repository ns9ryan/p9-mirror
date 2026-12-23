package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetVendorCodeDeletedLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetVendorCodeDeletedLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetVendorCodeDeletedLogic {
	return &GetVendorCodeDeletedLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetVendorCodeDeleted 获取已删除厂商代码
func (l *GetVendorCodeDeletedLogic) GetVendorCodeDeleted(in *vendorgame.GetVendorCodeRequest) (*vendorgame.GetVendorCodeDeletedResponse, error) {
	return l.svcCtx.HQSync.GetVendorCodeDeleted(l.ctx, in), nil
}
