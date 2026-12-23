// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package provider

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-game/api/internal/svc"
	"oa.98ent.com/p9/operator-game/api/internal/types"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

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
	l.Infof("[API PinTopGameProvider] request: provider_code=%s", req.ProviderCode)

	if l.svcCtx == nil || l.svcCtx.OperatorGameGrpcClient == nil {
		l.Errorf("[API PinTopGameProvider] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &pb.PinTopGameProviderRequest{
		ProviderCode: req.ProviderCode,
	}
	l.Infof("[API PinTopGameProvider] gRPC request: %+v", grpcReq)

	grpcResp, err := l.svcCtx.OperatorGameGrpcClient.GetGameProviderServiceClient().PinTopGameProvider(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API PinTopGameProvider] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %w", err)
	}

	if grpcResp == nil {
		l.Errorf("[API PinTopGameProvider] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	l.Infof("[API PinTopGameProvider] gRPC response: code=%d, message=%s", grpcResp.Code, grpcResp.Message)

	return &types.PinTopGameProviderResp{}, nil
}
