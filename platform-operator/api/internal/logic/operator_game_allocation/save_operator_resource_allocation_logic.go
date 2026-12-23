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

type SaveOperatorResourceAllocationLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 保存分站资源分配（通用，支持所有资源类型）
func NewSaveOperatorResourceAllocationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SaveOperatorResourceAllocationLogic {
	return &SaveOperatorResourceAllocationLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *SaveOperatorResourceAllocationLogic) SaveOperatorResourceAllocation(req *types.SaveOperatorResourceAllocationReq) (resp *types.SaveOperatorResourceAllocationResp, err error) {
	rpcResp, err := l.svcCtx.GameGrpcClient.GetOperatorGameAllocationServiceClient().SaveOperatorResourceAllocation(l.ctx, &platform_game.SaveOperatorResourceAllocationRequest{
		OperatorCode: req.OpCode,
		ResourceType: req.ResourceType,
		Items:        convertToRpcSaveOperatorResourceAllocationInfo(req.Items),
	})
	if err != nil {
		return nil, err
	}
	return &types.SaveOperatorResourceAllocationResp{
		Total:   rpcResp.Total,
		Created: rpcResp.Created,
		Deleted: rpcResp.Deleted,
		Exist:   rpcResp.Exist,
		Failed:  rpcResp.Failed,
	}, nil
}

func convertToRpcSaveOperatorResourceAllocationInfo(items []types.SaveOperatorResourceAllocationInfo) []*platform_game.SaveOperatorResourceAllocationInfo {
	rpcItems := make([]*platform_game.SaveOperatorResourceAllocationInfo, len(items))
	for i, item := range items {
		rpcItems[i] = &platform_game.SaveOperatorResourceAllocationInfo{
			Code:        item.Code,
			CheckStatus: item.CheckStatus,
		}
	}
	return rpcItems
}
