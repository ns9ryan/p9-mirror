package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchCancelBetsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchCancelBetsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchCancelBetsLogic {
	return &BatchCancelBetsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量取消待结算订单
func (l *BatchCancelBetsLogic) BatchCancelBets(in *orderpb.BatchCancelBetsRequest) (*operationpb.BatchOperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.BatchOperationResponse{}, nil
}
