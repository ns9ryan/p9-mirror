package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type RollbackSettlementLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewRollbackSettlementLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RollbackSettlementLogic {
	return &RollbackSettlementLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 回滚已结算订单
func (l *RollbackSettlementLogic) RollbackSettlement(in *orderpb.RollbackSettlementRequest) (*operationpb.OperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.OperationResponse{}, nil
}
