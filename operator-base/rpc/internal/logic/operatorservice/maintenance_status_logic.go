package operatorservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-base/rpc/internal/svc"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

// MaintenanceStatusLogic 处理分站维护请求，不调用其他服务RPC。
type MaintenanceStatusLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewMaintenanceStatusLogic 绑定当前请求上下文和本服务依赖，不在构造时写库。
func NewMaintenanceStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MaintenanceStatusLogic {
	return &MaintenanceStatusLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// MaintenanceStatus 复用本服务维护业务，未知内部错误统一返回，敏感快照不记日志。
func (l *MaintenanceStatusLogic) MaintenanceStatus(in *operatorpb.MaintenanceStatusReq) (*operatorpb.MaintenanceStatusResp, error) {
	result, err := l.svcCtx.Operator.MaintenanceStatus(l.ctx, in.GetOperatorCode())
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	return result, nil
}
