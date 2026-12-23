// 本文件负责事件 ID 预分配的 RPC 业务逻辑。
package logic

import (
	"context"

	"oa.98ent.com/p9/log-center/rpc/internal/svc"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"github.com/zeromicro/go-zero/core/logx"
)

type ReserveEventIdsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewReserveEventIdsLogic 创建绑定当前请求的 ID 预分配逻辑。
func NewReserveEventIdsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReserveEventIdsLogic {
	return &ReserveEventIdsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ReserveEventIds 为客户端预分配事件 ID 和对应凭证。
func (l *ReserveEventIdsLogic) ReserveEventIds(in *logcenter.ReserveEventIdsRequest) (*logcenter.ReserveEventIdsResponse, error) {
	reporting, err := l.svcCtx.Reporting()
	if err != nil {
		return nil, err
	}
	return reporting.Reserve(l.ctx, in)
}
