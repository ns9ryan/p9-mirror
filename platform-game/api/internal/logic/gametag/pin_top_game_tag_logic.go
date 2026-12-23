// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package gametag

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

type PinTopGameTagLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewPinTopGameTagLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameTagLogic {
	return &PinTopGameTagLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *PinTopGameTagLogic) PinTopGameTag(req *types.PinTopGameTagReq) (resp *types.PinTopGameTagResp, err error) {
	logger.Infof("[API PinTopGameTag] request: tag_id=%d", req.TagId)
	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		logger.Error("[API PinTopGameTag] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.PinTopGameTagRequest{
		TagId: req.TagId,
	}
	logger.Infof("[API PinTopGameTag] gRPC request: %+v", grpcReq)
	grpcResp, err := l.svcCtx.GameGrpcClient.GetGameTagServiceClient().PinTopGameTag(l.ctx, grpcReq)
	if err != nil {
		logger.Errorf("[API PinTopGameTag] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp == nil {
		logger.Error("[API PinTopGameTag] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}
	logger.Infof("[API PinTopGameTag] gRPC response: %+v", grpcResp)

	if grpcResp.Code != constant.CodeSuccess {
		logger.Errorf("[API PinTopGameTag] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	resp = &types.PinTopGameTagResp{}
	logger.Infof("[API PinTopGameTag] success")
	return resp, nil
}
