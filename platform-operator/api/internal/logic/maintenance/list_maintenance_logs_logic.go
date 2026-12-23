package maintenance

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/platform-operator/api/internal/svc"
	"oa.98ent.com/p9/platform-operator/api/internal/types"
	message "oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/maintenancepb"
)

type ListMaintenanceLogsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewListMaintenanceLogsLogic 构造本次维护日志查询。
func NewListMaintenanceLogsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMaintenanceLogsLogic {
	return &ListMaintenanceLogsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// ListMaintenanceLogs 核对独立日志权限后直接调用本站RPC，不操作原计划或分站资料。
func (l *ListMaintenanceLogsLogic) ListMaintenanceLogs(req *types.ListMaintenanceLogsRequest) (*types.ListMaintenanceLogsResponse, error) {
	ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second) // 日志查询总等待上限。
	defer cancel()
	ctx, err := maintenanceContext(ctx, l.svcCtx, "/operator-maintenance/logs") // 复用Core认证，日志查询单独检查接口权限。
	if err != nil {
		return nil, err
	}
	if l.svcCtx.MaintenanceRpc == nil {
		return nil, status.Error(codes.Unavailable, "维护RPC未配置")
	}
	rows, err := l.svcCtx.MaintenanceRpc.Logs(ctx, &message.MaintenanceLogsRequest{
		OperatorId: req.OperatorID, // 0查全部，否则筛选指定分站。
		Page:       req.Page,       // 当前页码，由RPC处理默认值。
		PageSize:   req.PageSize,   // 每页数量，由RPC限制上限。
	})
	if err != nil {
		return nil, err
	}
	result := &types.ListMaintenanceLogsResponse{
		List:  make([]types.MaintenanceLog, 0, len(rows.GetList())), // 当前页维护操作记录。
		Total: rows.GetTotal(),                                      // 符合筛选条件的记录总数。
	}
	for _, row := range rows.GetList() {
		result.List = append(result.List, types.MaintenanceLog{
			Id:        row.GetId(),                            // 操作日志ID。
			RequestNo: row.GetRequestNo(),                     // 本次操作的原请求编号。
			Action:    row.GetAction(),                        // 设置维护、恢复开放或踢人。
			SenderID:  row.GetSenderId(),                      // 原操作的总站管理员ID。
			CreatedAt: row.GetCreatedAt(),                     // 原操作首次保存的Unix毫秒时间。
			Messages:  maintenanceMessages(row.GetMessages()), // 原请求文案快照。
			Results:   maintenanceResults(row.GetResults()),   // 原保存结果，不表示当前分站执行状态。
		})
	}
	return result, nil
}
