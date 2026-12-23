package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetVendorDeviceLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetVendorDeviceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetVendorDeviceLogic {
	return &GetVendorDeviceLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetVendorDevice 获取设备类型
func (l *GetVendorDeviceLogic) GetVendorDevice(in *vendorgame.GetVendorDeviceRequest) (*vendorgame.GetVendorDeviceResponse, error) {
	return l.svcCtx.HQSync.GetVendorDevice(l.ctx, in), nil
}
