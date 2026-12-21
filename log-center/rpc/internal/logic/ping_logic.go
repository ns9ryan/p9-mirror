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

func NewPingLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PingLogic {
	return &PingLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *PingLogic) Ping(_ *logcenter.Empty) (*logcenter.Empty, error) {
	return &logcenter.Empty{}, nil
}
