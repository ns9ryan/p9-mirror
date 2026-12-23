// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package channel

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-game/api/internal/svc"
	"oa.98ent.com/p9/operator-game/api/internal/types"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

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
	l.Infof("[API PinTopGameChannel] request: channel_code=%s", req.ChannelCode)

	if l.svcCtx == nil || l.svcCtx.OperatorGameGrpcClient == nil {
		l.Errorf("[API PinTopGameChannel] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &pb.PinTopGameChannelRequest{
		ChannelCode: req.ChannelCode,
	}
	l.Infof("[API PinTopGameChannel] gRPC request: %+v", grpcReq)

	grpcResp, err := l.svcCtx.OperatorGameGrpcClient.GetGameChannelServiceClient().PinTopGameChannel(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API PinTopGameChannel] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %w", err)
	}

	if grpcResp == nil {
		l.Errorf("[API PinTopGameChannel] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	l.Infof("[API PinTopGameChannel] gRPC response: code=%d, message=%s", grpcResp.Code, grpcResp.Message)

	return &types.PinTopGameChannelResp{}, nil
}
