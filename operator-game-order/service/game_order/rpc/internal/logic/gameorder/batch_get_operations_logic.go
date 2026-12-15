package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchGetOperationsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchGetOperationsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchGetOperationsLogic {
	return &BatchGetOperationsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量查询订单操作结果
func (l *BatchGetOperationsLogic) BatchGetOperations(in *operationpb.BatchGetOperationsRequest) (*operationpb.BatchGetOperationsResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.BatchGetOperationsResponse{}, nil
}
