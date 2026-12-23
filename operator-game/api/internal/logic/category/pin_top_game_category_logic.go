// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package category

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-game/api/internal/svc"
	"oa.98ent.com/p9/operator-game/api/internal/types"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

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
	l.Infof("[API PinTopGameCategory] request: category_code=%s", req.CategoryCode)

	if l.svcCtx == nil || l.svcCtx.OperatorGameGrpcClient == nil {
		l.Errorf("[API PinTopGameCategory] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &pb.PinTopGameCategoryRequest{
		CategoryCode: req.CategoryCode,
	}
	l.Infof("[API PinTopGameCategory] gRPC request: %+v", grpcReq)

	grpcResp, err := l.svcCtx.OperatorGameGrpcClient.GetGameCategoryServiceClient().PinTopGameCategory(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API PinTopGameCategory] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %w", err)
	}

	if grpcResp == nil {
		l.Errorf("[API PinTopGameCategory] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	l.Infof("[API PinTopGameCategory] gRPC response: code=%d, message=%s", grpcResp.Code, grpcResp.Message)

	return &types.PinTopGameCategoryResp{}, nil
}
