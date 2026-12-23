package operatorservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-base/rpc/internal/svc"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

// PollMaintenanceLogic 处理分站维护请求，不调用其他服务RPC。
type PollMaintenanceLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewPollMaintenanceLogic 绑定当前请求上下文和本服务依赖，不在构造时写库。
func NewPollMaintenanceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PollMaintenanceLogic {
	return &PollMaintenanceLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// PollMaintenance 复用本服务维护业务，未知内部错误统一返回，敏感快照不记日志。
func (l *PollMaintenanceLogic) PollMaintenance(in *operatorpb.PollMaintenanceReq) (*operatorpb.PollMaintenanceResp, error) {
	// 将 agent 的两类重试位置传给本站维护服务，轮询本身不确认投递。
	result, err := l.svcCtx.Operator.PollMaintenance(l.ctx, in)
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	return result, nil
}
