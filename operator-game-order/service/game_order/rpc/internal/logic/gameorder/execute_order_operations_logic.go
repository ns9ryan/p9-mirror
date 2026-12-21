package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ExecuteOrderOperationsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewExecuteOrderOperationsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ExecuteOrderOperationsLogic {
	return &ExecuteOrderOperationsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 按顺序执行单个订单的操作
func (l *ExecuteOrderOperationsLogic) ExecuteOrderOperations(in *orderpb.ExecuteOrderOperationsRequest) (*operationpb.ExecuteOrderOperationsResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.ExecuteOrderOperationsResponse{}, nil
}
