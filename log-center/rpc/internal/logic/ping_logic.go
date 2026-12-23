// 本文件负责服务探活的 RPC 业务逻辑。
package logic

import (
	"context"

	"oa.98ent.com/p9/log-center/rpc/internal/svc"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"github.com/zeromicro/go-zero/core/logx"
)

type PingLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewPingLogic 创建当前请求的探活逻辑。
func NewPingLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PingLogic {
	return &PingLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// Ping 处理 Log Center RPC 探活请求。
func (l *PingLogic) Ping(_ *logcenter.Empty) (*logcenter.Empty, error) {
	return &logcenter.Empty{}, nil
}
