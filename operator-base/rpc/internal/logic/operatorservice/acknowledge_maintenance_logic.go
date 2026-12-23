package operatorservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-base/rpc/ent/maintenanceevent"
	"oa.98ent.com/p9/operator-base/rpc/internal/svc"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

// AcknowledgeMaintenanceLogic 保存维护执行回执，不跨服务调用。
type AcknowledgeMaintenanceLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewAcknowledgeMaintenanceLogic 仅绑定当前请求。
func NewAcknowledgeMaintenanceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AcknowledgeMaintenanceLogic {
	return &AcknowledgeMaintenanceLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// AcknowledgeMaintenance 完成后返回受理结果，不代表浏览器已收到提醒。
func (l *AcknowledgeMaintenanceLogic) AcknowledgeMaintenance(in *operatorpb.AcknowledgeMaintenanceReq) (*operatorpb.MaintenanceActionResp, error) {
	if err := l.svcCtx.Operator.AuthorizeMaintenance(l.ctx); err != nil {
		return nil, err
	}
	if len(in.GetIds()) > 50 {
		return nil, status.Error(codes.InvalidArgument, "每批最多50个事件")
	}
	for _, id := range in.GetIds() {
		if id <= 0 {
			return nil, status.Error(codes.InvalidArgument, "事件ID无效")
		}
	}
	if len(in.GetIds()) == 0 {
		return &operatorpb.MaintenanceActionResp{}, nil
	}
	err := l.svcCtx.DB.MaintenanceEvent.Update().
		Where(maintenanceevent.IDIn(in.Ids...), maintenanceevent.LogoutCompletedEQ(true)).
		SetAcknowledged(true).
		Exec(l.ctx)
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	return &operatorpb.MaintenanceActionResp{}, nil
}
