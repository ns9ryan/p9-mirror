package logic

import (
	"context"

	"oa.98ent.com/p9/log-center/rpc/internal/svc"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"github.com/zeromicro/go-zero/core/logx"
)

type ReportEventLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewReportEventLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReportEventLogic {
	return &ReportEventLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ReportEventLogic) ReportEvent(in *logcenter.ReportEventRequest) (*logcenter.ReportEventResponse, error) {
	reporting, err := l.svcCtx.Reporting()
	if err != nil {
		return nil, err
	}
	return reporting.Report(l.ctx, in)
}
