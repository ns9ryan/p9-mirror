package logic

import (
	"context"

	"oa.98ent.com/p9/log-center/rpc/internal/svc"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchReportEventsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchReportEventsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchReportEventsLogic {
	return &BatchReportEventsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *BatchReportEventsLogic) BatchReportEvents(in *logcenter.BatchReportEventsRequest) (*logcenter.BatchReportEventsResponse, error) {
	reporting, err := l.svcCtx.Reporting()
	if err != nil {
		return nil, err
	}
	results, err := reporting.Batch(l.ctx, in.GetEvents())
	if err != nil {
		return nil, err
	}
	return &logcenter.BatchReportEventsResponse{Results: results}, nil
}
