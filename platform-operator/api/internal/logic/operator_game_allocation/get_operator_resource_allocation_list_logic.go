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

type GetOperatorResourceAllocationListLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 获取分站资源分配列表（通用，支持所有资源类型）
func NewGetOperatorResourceAllocationListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetOperatorResourceAllocationListLogic {
	return &GetOperatorResourceAllocationListLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetOperatorResourceAllocationListLogic) GetOperatorResourceAllocationList(req *types.GetOperatorResourceAllocationListReq) (resp *types.GetOperatorResourceAllocationListResp, err error) {
	// 调用 RPC 获取分站资源分配列表
	rpcResp, err := l.svcCtx.GameGrpcClient.GetOperatorGameAllocationServiceClient().GetOperatorResourceAllocationList(l.ctx, &platform_game.GetOperatorResourceListRequest{
		OperatorCode: req.OpCode,
		ResourceType: req.ResourceType,
		Code:         req.Code,
	})
	if err != nil {
		l.Error("GetOperatorResourceAllocationList error:", err)
		return nil, err
	}

	// 构建响应
	resp = &types.GetOperatorResourceAllocationListResp{}

	// 转换数据
	for _, item := range rpcResp.Items {
		resp.Items = append(resp.Items, types.OperatorResourceInfo{
			Id:           item.Id,
			OpCode:       item.OperatorCode,
			ResourceType: item.ResourceType,
			Code:         item.Code,
			Name:         item.Name,
			Status:       item.Status,
			CheckStatus:  item.CheckStatus,
			CreatedAt:    item.CreatedAt,
			UpdatedAt:    item.UpdatedAt,
		})
	}

	return resp, nil
}
