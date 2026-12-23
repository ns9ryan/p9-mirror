package operatorgameallocationservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchUpdateOperatorResourceAllocationStatusLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchUpdateOperatorResourceAllocationStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchUpdateOperatorResourceAllocationStatusLogic {
	return &BatchUpdateOperatorResourceAllocationStatusLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量修改分站资源分配状态（通用，支持所有资源类型）
func (l *BatchUpdateOperatorResourceAllocationStatusLogic) BatchUpdateOperatorResourceAllocationStatus(in *platform_game.BatchUpdateOperatorResourceStatusRequest) (_ *platform_game.BatchUpdateOperatorResourceStatusResp, err error) {
	l.Infof("[RPC BatchUpdateOperatorResourceAllocationStatus] received req: operator_code: %s, resource_type: %s, %d codes", in.OperatorCode, in.ResourceType, len(in.Codes))

	var affected int64

	snapshot := &logic.GameOperationSnapshot{TargetID: in.OperatorCode}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.allocation.batch-update", &err, func(error) audit.Operation {
		snapshot.After = map[string]any{
			"operator_code": in.OperatorCode,
			"resource_type": in.ResourceType,
			"status":        in.Status,
			"affected":      affected,
		}
		return snapshot.Operation("game-allocation", err)
	})()

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC BatchUpdateOperatorResourceAllocationStatus] DAO Manager not available")
		return &platform_game.BatchUpdateOperatorResourceStatusResp{}, nil
	}

	if len(in.Codes) == 0 {
		return &platform_game.BatchUpdateOperatorResourceStatusResp{
			Total:   0,
			Success: 0,
			Failed:  0,
		}, nil
	}

	affectCount, err := l.svcCtx.DAOManager.OperatorGameAllocation.BatchUpdateResourceStatus(l.ctx, in.OperatorCode, in.ResourceType, in.Codes, int16(in.Status))
	if err != nil {
		l.Errorf("[RPC BatchUpdateOperatorResourceAllocationStatus] batch update failed: %v", err)
		return &platform_game.BatchUpdateOperatorResourceStatusResp{
			Total:   int64(len(in.Codes)),
			Success: 0,
			Failed:  int64(len(in.Codes)),
		}, nil
	}
	affected = int64(affectCount)

	l.Infof("[RPC BatchUpdateOperatorResourceAllocationStatus] success: updated %d records", affected)

	return &platform_game.BatchUpdateOperatorResourceStatusResp{
		Total:   int64(len(in.Codes)),
		Success: affected,
		Failed:  int64(len(in.Codes)) - affected,
	}, nil
}
