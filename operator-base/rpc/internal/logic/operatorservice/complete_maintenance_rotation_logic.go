package operatorservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-base/rpc/internal/svc"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

// CompleteMaintenanceRotationLogic 保存维护执行回执，不跨服务调用。
type CompleteMaintenanceRotationLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewCompleteMaintenanceRotationLogic 仅绑定当前请求。
func NewCompleteMaintenanceRotationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CompleteMaintenanceRotationLogic {
	return &CompleteMaintenanceRotationLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// CompleteMaintenanceRotation 完成后返回受理结果，不代表浏览器已收到提醒。
func (l *CompleteMaintenanceRotationLogic) CompleteMaintenanceRotation(in *operatorpb.CompleteMaintenanceRotationReq) (*operatorpb.MaintenanceActionResp, error) {
	err := l.svcCtx.Operator.CompleteMaintenanceRotation(l.ctx, in)
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	return &operatorpb.MaintenanceActionResp{}, nil
}
