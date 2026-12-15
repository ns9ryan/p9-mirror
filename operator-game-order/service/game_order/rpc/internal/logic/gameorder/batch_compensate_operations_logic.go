package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchCompensateOperationsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchCompensateOperationsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchCompensateOperationsLogic {
	return &BatchCompensateOperationsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量补偿订单操作
func (l *BatchCompensateOperationsLogic) BatchCompensateOperations(in *operationpb.BatchCompensateOperationsRequest) (*operationpb.BatchOperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.BatchOperationResponse{}, nil
}
