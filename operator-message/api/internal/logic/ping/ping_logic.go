// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package ping

import (
	"context"

	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type PingLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewPingLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PingLogic {
	return &PingLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// Ping 只检查当前API是否可响应，不调用RPC或数据库。
func (l *PingLogic) Ping() (resp *types.PingResponse, err error) {
	return &types.PingResponse{}, nil
}
