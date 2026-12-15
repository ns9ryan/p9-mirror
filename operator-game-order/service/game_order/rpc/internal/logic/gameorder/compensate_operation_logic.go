package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CompensateOperationLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCompensateOperationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CompensateOperationLogic {
	return &CompensateOperationLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 补偿指定订单操作
func (l *CompensateOperationLogic) CompensateOperation(in *operationpb.CompensateOperationRequest) (*operationpb.OperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.OperationResponse{}, nil
}
