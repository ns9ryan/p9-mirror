// 本文件负责单条上报的 RPC 业务逻辑。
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

// NewReportEventLogic 创建绑定当前请求的单条上报逻辑。
func NewReportEventLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReportEventLogic {
	return &ReportEventLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ReportEvent 处理单条审计事件上报并返回接收状态。
func (l *ReportEventLogic) ReportEvent(in *logcenter.ReportEventRequest) (*logcenter.ReportEventResponse, error) {
	reporting, err := l.svcCtx.Reporting()
	if err != nil {
		return nil, err
	}
	return reporting.Report(l.ctx, in)
}
