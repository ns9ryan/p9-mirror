package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchSettleOrdersLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchSettleOrdersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchSettleOrdersLogic {
	return &BatchSettleOrdersLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量结算会员游戏明细
func (l *BatchSettleOrdersLogic) BatchSettleOrders(in *orderpb.BatchSettleOrdersRequest) (*operationpb.BatchOperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.BatchOperationResponse{}, nil
}
