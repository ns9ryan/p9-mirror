// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package provider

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

type PinTopGameProviderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewPinTopGameProviderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameProviderLogic {
	return &PinTopGameProviderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *PinTopGameProviderLogic) PinTopGameProvider(req *types.PinTopGameProviderReq) (resp *types.PinTopGameProviderResp, err error) {
	logger.Infof("[API PinTopGameProvider] request: provider_code=%s", req.ProviderCode)
	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		logger.Error("[API PinTopGameProvider] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.PinTopGameProviderRequest{
		ProviderCode: req.ProviderCode,
	}
	logger.Infof("[API PinTopGameProvider] gRPC request: %+v", grpcReq)
	grpcResp, err := l.svcCtx.GameGrpcClient.GetGameProviderServiceClient().PinTopGameProvider(l.ctx, grpcReq)
	if err != nil {
		logger.Errorf("[API PinTopGameProvider] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp == nil {
		logger.Error("[API PinTopGameProvider] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}
	logger.Infof("[API PinTopGameProvider] gRPC response: %+v", grpcResp)

	if grpcResp.Code != constant.CodeSuccess {
		logger.Errorf("[API PinTopGameProvider] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	resp = &types.PinTopGameProviderResp{}
	logger.Infof("[API PinTopGameProvider] success")
	return resp, nil
}
