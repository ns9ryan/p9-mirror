// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package game

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-game/api/internal/svc"
	"oa.98ent.com/p9/operator-game/api/internal/types"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type PinTopGameLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewPinTopGameLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameLogic {
	return &PinTopGameLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *PinTopGameLogic) PinTopGame(req *types.PinTopGameReq) (resp *types.PinTopGameResp, err error) {
	l.Infof("[API PinTopGame] request: game_code=%s", req.GameCode)

	if l.svcCtx == nil || l.svcCtx.OperatorGameGrpcClient == nil {
		l.Errorf("[API PinTopGame] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &pb.PinTopGameRequest{
		GameCode: req.GameCode,
	}
	l.Infof("[API PinTopGame] gRPC request: %+v", grpcReq)

	grpcResp, err := l.svcCtx.OperatorGameGrpcClient.GetGameServiceClient().PinTopGame(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API PinTopGame] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %w", err)
	}

	if grpcResp == nil {
		l.Errorf("[API PinTopGame] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	l.Infof("[API PinTopGame] gRPC response: code=%d, message=%s", grpcResp.Code, grpcResp.Message)

	return &types.PinTopGameResp{}, nil
}
