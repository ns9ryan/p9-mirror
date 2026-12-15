package gameorderlogic

import (
	"context"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetOperationLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetOperationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetOperationLogic {
	return &GetOperationLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 查询订单操作结果
func (l *GetOperationLogic) GetOperation(in *operationpb.GetOperationRequest) (*operationpb.GetOperationResponse, error) {
	// todo: add your logic here and delete this line

	return &operationpb.GetOperationResponse{}, nil
}
