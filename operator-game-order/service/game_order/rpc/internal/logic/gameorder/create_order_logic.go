package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCreateOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateOrderLogic {
	return &CreateOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 创建会员游戏明细
func (l *CreateOrderLogic) CreateOrder(in *orderpb.CreateOrderRequest) (*operationpb.OperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.OperationResponse{}, nil
}
