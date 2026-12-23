package operatorservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-base/rpc/internal/svc"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type MaintenanceDetailLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewMaintenanceDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MaintenanceDetailLogic {
	return &MaintenanceDetailLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 公开只读查询指定分站维护事件的时间及文案，不返回内部快照。
// MaintenanceDetail 查询公开维护快照，不读取会话摘要，不调用其他服务。
func (l *MaintenanceDetailLogic) MaintenanceDetail(in *operatorpb.MaintenanceDetailReq) (*operatorpb.MaintenanceDetailResp, error) {
	result, err := l.svcCtx.Operator.MaintenanceDetail(l.ctx, in)
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	return result, nil
}
