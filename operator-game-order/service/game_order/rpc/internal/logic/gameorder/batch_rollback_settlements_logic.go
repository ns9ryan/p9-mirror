package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchRollbackSettlementsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchRollbackSettlementsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchRollbackSettlementsLogic {
	return &BatchRollbackSettlementsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 批量回滚结算
func (l *BatchRollbackSettlementsLogic) BatchRollbackSettlements(in *orderpb.BatchRollbackSettlementsRequest) (*operationpb.BatchOperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.BatchOperationResponse{}, nil
}
