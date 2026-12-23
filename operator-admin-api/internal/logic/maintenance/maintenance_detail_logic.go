// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package maintenance

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	maintenance "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

type MaintenanceDetailLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 公开按分站编码和维护事件ID查询历史文案，只读，不要求Token
func NewMaintenanceDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MaintenanceDetailLogic {
	return &MaintenanceDetailLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// MaintenanceDetail API直接查询本站base的公开历史文案，超时或查错不能冒充空消息。
func (l *MaintenanceDetailLogic) MaintenanceDetail(req *types.MaintenanceDetailRequest) (*types.MaintenanceDetailResponse, error) {
	if req == nil || !maintenanceOperatorPattern.MatchString(req.OperatorCode) || req.EventID <= 0 {
		return nil, status.Error(codes.InvalidArgument, "分站编码或维护事件ID无效")
	}
	if l.svcCtx.OperatorBaseRpc == nil {
		return nil, status.Error(codes.Unavailable, "维护查询RPC未配置")
	}
	ctx, cancel := context.WithTimeout(l.ctx, 3*time.Second) // 与公开状态查询使用相同超时。
	defer cancel()
	result, err := l.svcCtx.OperatorBaseRpc.MaintenanceDetail(ctx, &maintenance.MaintenanceDetailReq{
		OperatorCode: req.OperatorCode, // 明确限定事件所属分站。
		EventId:      req.EventID,      // WS提供的事件编号，不用普通消息ID。
	})
	if err != nil {
		return nil, err
	}
	return &types.MaintenanceDetailResponse{
		EventID:  result.GetEventId(),                       // 历史事件编号。
		Revision: result.GetRevision(),                      // 前端核对当前版本，旧事件不能覆盖新计划。
		Kind:     result.GetKind(),                          // 提前提醒、开始、结束或踢线。
		StartsAt: result.GetStartsAt(),                      // 原事件开始Unix毫秒。
		EndsAt:   result.GetEndsAt(),                        // 原事件预计结束或实际开放Unix毫秒。
		Messages: maintenanceMessages(result.GetMessages()), // 原事件的语言快照。
	}, nil
}
