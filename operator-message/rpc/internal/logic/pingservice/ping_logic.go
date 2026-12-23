package pingservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/pingpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type PingLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewPingLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PingLogic {
	return &PingLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 检查 RPC 是否可响应，不检查数据库或通知保存结果。
func (l *PingLogic) Ping(in *pingpb.PingRequest) (*pingpb.PingResponse, error) {
	return &pingpb.PingResponse{}, nil
}
