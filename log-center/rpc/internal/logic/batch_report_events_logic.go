// 本文件负责批量上报的 RPC 业务逻辑。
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

// NewBatchReportEventsLogic 创建绑定当前请求的批量上报逻辑。
func NewBatchReportEventsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchReportEventsLogic {
	return &BatchReportEventsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// BatchReportEvents 处理批量事件上报并返回各项接收结果。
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
