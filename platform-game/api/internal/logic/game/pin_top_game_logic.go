// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package game

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/api/internal/constant"
	"oa.98ent.com/p9/platform-game/api/internal/svc"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/bytedance/gopkg/util/logger"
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
	logger.Infof("[API PinTopGame] request: game_code=%s", req.GameCode)
	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		logger.Error("[API PinTopGame] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.PinTopGameRequest{
		GameCode: req.GameCode,
	}
	logger.Infof("[API PinTopGame] gRPC request: %+v", grpcReq)
	grpcResp, err := l.svcCtx.GameGrpcClient.GetGameServiceClient().PinTopGame(l.ctx, grpcReq)
	if err != nil {
		logger.Errorf("[API PinTopGame] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp == nil {
		logger.Error("[API PinTopGame] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}
	logger.Infof("[API PinTopGame] gRPC response: %+v", grpcResp)

	if grpcResp.Code != constant.CodeSuccess {
		logger.Errorf("[API PinTopGame] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	resp = &types.PinTopGameResp{}
	logger.Infof("[API PinTopGame] success")
	return resp, nil
}
