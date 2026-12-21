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

func NewReserveEventIdsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReserveEventIdsLogic {
	return &ReserveEventIdsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ReserveEventIdsLogic) ReserveEventIds(in *logcenter.ReserveEventIdsRequest) (*logcenter.ReserveEventIdsResponse, error) {
	reporting, err := l.svcCtx.Reporting()
	if err != nil {
		return nil, err
	}
	return reporting.Reserve(l.ctx, in)
}
