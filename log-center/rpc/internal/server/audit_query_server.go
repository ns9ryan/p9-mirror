// 本文件负责查询 RPC 到业务逻辑的转发。
package server

import (
	"context"

	"oa.98ent.com/p9/log-center/rpc/internal/logic"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"
)

// ListEvents 将列表请求转交审计查询逻辑。
func (s *LogCenterServer) ListEvents(ctx context.Context, in *logcenter.ListEventsRequest) (*logcenter.ListEventsResponse, error) {
	return logic.NewAuditQueryLogic(ctx, s.svcCtx).ListEvents(in)
}

// GetEvent 将详情请求转交审计查询逻辑。
func (s *LogCenterServer) GetEvent(ctx context.Context, in *logcenter.GetEventRequest) (*logcenter.AuditEvent, error) {
	return logic.NewAuditQueryLogic(ctx, s.svcCtx).GetEvent(in)
}

// SummarizeEvents 将汇总请求转交审计查询逻辑。
func (s *LogCenterServer) SummarizeEvents(ctx context.Context, in *logcenter.SummarizeEventsRequest) (*logcenter.SummarizeEventsResponse, error) {
	return logic.NewAuditQueryLogic(ctx, s.svcCtx).SummarizeEvents(in)
}
