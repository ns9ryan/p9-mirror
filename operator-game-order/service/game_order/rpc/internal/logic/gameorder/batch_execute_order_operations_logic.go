package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchExecuteOrderOperationsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchExecuteOrderOperationsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchExecuteOrderOperationsLogic {
	return &BatchExecuteOrderOperationsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量执行订单操作，全部参数校验通过后按订单分发
func (l *BatchExecuteOrderOperationsLogic) BatchExecuteOrderOperations(in *orderpb.BatchExecuteOrderOperationsRequest) (*operationpb.BatchExecuteOrderOperationsResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.BatchExecuteOrderOperationsResponse{}, nil
}
