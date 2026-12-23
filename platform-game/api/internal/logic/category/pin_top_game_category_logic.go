// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package category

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

type PinTopGameCategoryLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewPinTopGameCategoryLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameCategoryLogic {
	return &PinTopGameCategoryLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *PinTopGameCategoryLogic) PinTopGameCategory(req *types.PinTopGameCategoryReq) (resp *types.PinTopGameCategoryResp, err error) {
	logger.Infof("[API PinTopGameCategory] request: category_code=%s", req.CategoryCode)
	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		logger.Error("[API PinTopGameCategory] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.PinTopGameCategoryRequest{
		CategoryCode: req.CategoryCode,
	}
	logger.Infof("[API PinTopGameCategory] gRPC request: %+v", grpcReq)
	grpcResp, err := l.svcCtx.GameGrpcClient.GetGameCategoryServiceClient().PinTopGameCategory(l.ctx, grpcReq)
	if err != nil {
		logger.Errorf("[API PinTopGameCategory] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp == nil {
		logger.Error("[API PinTopGameCategory] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}
	logger.Infof("[API PinTopGameCategory] gRPC response: %+v", grpcResp)

	if grpcResp.Code != constant.CodeSuccess {
		logger.Errorf("[API PinTopGameCategory] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	resp = &types.PinTopGameCategoryResp{}
	logger.Infof("[API PinTopGameCategory] success")
	return resp, nil
}
