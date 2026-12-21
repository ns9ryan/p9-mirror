package server

import (
	"context"

	"oa.98ent.com/p9/log-center/rpc/internal/logic"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"
)

func (s *LogCenterServer) ListEvents(ctx context.Context, in *logcenter.ListEventsRequest) (*logcenter.ListEventsResponse, error) {
	return logic.NewAuditQueryLogic(ctx, s.svcCtx).ListEvents(in)
}

func (s *LogCenterServer) GetEvent(ctx context.Context, in *logcenter.GetEventRequest) (*logcenter.AuditEvent, error) {
	return logic.NewAuditQueryLogic(ctx, s.svcCtx).GetEvent(in)
}

func (s *LogCenterServer) SummarizeEvents(ctx context.Context, in *logcenter.SummarizeEventsRequest) (*logcenter.SummarizeEventsResponse, error) {
	return logic.NewAuditQueryLogic(ctx, s.svcCtx).SummarizeEvents(in)
}
