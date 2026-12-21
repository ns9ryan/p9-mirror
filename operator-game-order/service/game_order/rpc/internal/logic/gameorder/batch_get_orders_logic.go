package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchGetOrdersLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchGetOrdersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchGetOrdersLogic {
	return &BatchGetOrdersLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量查询订单，按请求顺序返回
func (l *BatchGetOrdersLogic) BatchGetOrders(in *orderpb.BatchGetOrdersRequest) (*orderpb.BatchGetOrdersResponse, error) {
	// todo: add your logic here and delete this line

	return &orderpb.BatchGetOrdersResponse{}, nil
}
