// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package operator_game_allocation

import (
	"context"

	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
	"oa.98ent.com/p9/platform-operator/api/internal/svc"
	"oa.98ent.com/p9/platform-operator/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchUpdateOperatorResourceAllocationStatusLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 批量修改分站资源分配状态（通用，支持所有资源类型）
func NewBatchUpdateOperatorResourceAllocationStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchUpdateOperatorResourceAllocationStatusLogic {
	return &BatchUpdateOperatorResourceAllocationStatusLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *BatchUpdateOperatorResourceAllocationStatusLogic) BatchUpdateOperatorResourceAllocationStatus(req *types.BatchUpdateOperatorResourceAllocationStatusReq) (resp *types.BatchUpdateOperatorResourceAllocationStatusResp, err error) {
	// 调用 RPC 批量修改分站资源分配状态
	rpcResp, err := l.svcCtx.GameGrpcClient.GetOperatorGameAllocationServiceClient().BatchUpdateOperatorResourceAllocationStatus(l.ctx, &platform_game.BatchUpdateOperatorResourceStatusRequest{
		OperatorCode: req.OperatorCode,
		ResourceType: req.ResourceType,
		Codes:        req.Codes,
		Status:       req.Status,
	})
	if err != nil {
		l.Error("BatchUpdateOperatorResourceAllocationStatus error:", err)
		return nil, err
	}

	// 构建响应
	resp = &types.BatchUpdateOperatorResourceAllocationStatusResp{
		Total:   rpcResp.Total,
		Success: rpcResp.Success,
		Failed:  rpcResp.Failed,
	}

	return resp, nil
}
