package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchCreateOrdersLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchCreateOrdersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchCreateOrdersLogic {
	return &BatchCreateOrdersLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量创建会员游戏明细
func (l *BatchCreateOrdersLogic) BatchCreateOrders(in *orderpb.BatchCreateOrdersRequest) (*operationpb.BatchOperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.BatchOperationResponse{}, nil
}
