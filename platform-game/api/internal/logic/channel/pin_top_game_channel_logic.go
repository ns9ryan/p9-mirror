// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package channel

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

type PinTopGameChannelLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewPinTopGameChannelLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameChannelLogic {
	return &PinTopGameChannelLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *PinTopGameChannelLogic) PinTopGameChannel(req *types.PinTopGameChannelReq) (resp *types.PinTopGameChannelResp, err error) {
	logger.Infof("[API PinTopGameChannel] request: channel_code=%s", req.ChannelCode)
	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		logger.Error("[API PinTopGameChannel] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.PinTopGameChannelRequest{
		ChannelCode: req.ChannelCode,
	}
	logger.Infof("[API PinTopGameChannel] gRPC request: %+v", grpcReq)
	grpcResp, err := l.svcCtx.GameGrpcClient.GetGameChannelServiceClient().PinTopGameChannel(l.ctx, grpcReq)
	if err != nil {
		logger.Errorf("[API PinTopGameChannel] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp == nil {
		logger.Error("[API PinTopGameChannel] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}
	logger.Infof("[API PinTopGameChannel] gRPC response: %+v", grpcResp)

	if grpcResp.Code != constant.CodeSuccess {
		logger.Errorf("[API PinTopGameChannel] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	resp = &types.PinTopGameChannelResp{}
	logger.Infof("[API PinTopGameChannel] success")
	return resp, nil
}
