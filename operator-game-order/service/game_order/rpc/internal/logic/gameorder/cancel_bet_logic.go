package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CancelBetLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCancelBetLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CancelBetLogic {
	return &CancelBetLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 取消待结算订单
func (l *CancelBetLogic) CancelBet(in *orderpb.CancelBetRequest) (*operationpb.OperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.OperationResponse{}, nil
}
