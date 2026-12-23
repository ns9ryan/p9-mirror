// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package operator_game_allocation

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
	"oa.98ent.com/p9/platform-operator/api/internal/svc"
	"oa.98ent.com/p9/platform-operator/api/internal/types"
	"oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/operatorpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListGameAllocationsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 获取游戏资源分配列表
func NewListGameAllocationsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListGameAllocationsLogic {
	return &ListGameAllocationsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListGameAllocationsLogic) ListGameAllocations(req *types.ListGameAllocationsRequest) (resp *types.ListGameAllocationsResponse, err error) {
	l.Infof("[API ListGameAllocations] received req: op_code=%s, page=%d, page_size=%d", req.OpCode, req.Page, req.PageSize)

	// 第一步：从分站 RPC 获取分站列表
	var keyword *string
	if req.OpCode != "" {
		keyword = &req.OpCode
	}
	if req.PageSize <= 0 {
		req.PageSize = 10 // 默认每页 10 条
	}
	if req.Page <= 0 {
		req.Page = 1 // 默认第一页
	}
	if req.PageSize > 1000 {
		req.PageSize = 1000 // 最大每页 1000 条
	}
	operatorResp, err := l.svcCtx.OperatorRpc.List(l.ctx, &operatorpb.ListOperatorsRequest{
		Page:     int64(req.Page),
		PageSize: int64(req.PageSize),
		Keyword:  keyword,
	})
	if err != nil {
		l.Errorf("[API ListGameAllocations] query operators from RPC failed: %v", err)
		return nil, fmt.Errorf("query operators failed: %v", err)
	}

	if operatorResp == nil || operatorResp.List == nil {
		l.Infof("[API ListGameAllocations] empty operators from RPC")
		return &types.ListGameAllocationsResponse{
			Total: 0,
			Page:  int32(req.Page),
		}, nil
	}

	// 第二步：转换为 platform_game.OperatorInfo 格式
	gameOperators := make([]*platform_game.OperatorInfo, 0, len(operatorResp.List))
	for _, op := range operatorResp.List {
		gameOperators = append(gameOperators, &platform_game.OperatorInfo{
			Id:        op.Id,
			Code:      op.Code,
			Name:      op.Name,
			UpdatedAt: op.UpdatedAt,
		})
	}

	// 第三步：调用 platform-game RPC，传入分站列表
	rpcResp, err := l.svcCtx.GameGrpcClient.GetOperatorGameAllocationServiceClient().GetOperatorGameAllocationList(l.ctx, &platform_game.GetOperatorGameAllocationListRequest{
		Page:         int32(req.Page),
		PageSize:     int32(req.PageSize),
		OperatorCode: req.OpCode,
		Status:       req.Status,
		Operators:    gameOperators, // 传入分站列表
	})
	if err != nil {
		l.Errorf("[API ListGameAllocations] call game RPC failed: %v", err)
		return nil, fmt.Errorf("get game allocations failed: %v", err)
	}

	// 第四步：构建响应
	resp = &types.ListGameAllocationsResponse{
		Code:     rpcResp.Code,
		Message:  rpcResp.Message,
		Total:    operatorResp.Total,
		Page:     rpcResp.Page,
		PageSize: rpcResp.PageSize,
	}

	// 转换数据
	for _, item := range rpcResp.Items {
		resp.Items = append(resp.Items, types.OperatorGameAllocationInfo{
			Id:                item.Id,
			OpCode:            item.OperatorCode,
			OpName:            item.OpName,
			GameCount:         item.GameCount,
			GameCategoryCount: item.GameCategoryCount,
			GameProviderCount: item.GameProviderCount,
			GameChannelCount:  item.GameChannelCount,
			UpdatedAt:         item.UpdatedAt,
		})
	}

	l.Infof("[API ListGameAllocations] success: total=%d, returned=%d", operatorResp.Total, len(rpcResp.Items))
	return resp, nil
}
