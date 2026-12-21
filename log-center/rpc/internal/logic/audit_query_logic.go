package logic

import (
	"context"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/log-center/internal/query"
	"oa.98ent.com/p9/log-center/rpc/internal/svc"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"
)

type AuditQueryLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewAuditQueryLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AuditQueryLogic {
	return &AuditQueryLogic{ctx: ctx, svcCtx: svcCtx}
}

func scopedFilter(filters map[string]string, realm, site string) (query.Filter, error) {
	if !(realm == string(sdk.Platform) && site == "" || realm == string(sdk.Operator) && site != "") {
		return query.Filter{}, status.Error(codes.PermissionDenied, "invalid caller scope")
	}
	return query.ParseScopedFilter(filters, &query.Claims{Realm: realm, SiteCode: site})
}

func (l *AuditQueryLogic) ListEvents(in *logcenter.ListEventsRequest) (*logcenter.ListEventsResponse, error) {
	f, err := scopedFilter(in.GetFilters(), in.GetCallerRealm(), in.GetCallerSiteCode())
	if err != nil {
		return nil, err
	}
	if l.svcCtx.AuditEvents == nil {
		return nil, status.Error(codes.Unavailable, "audit query unavailable")
	}
	page, err := l.svcCtx.AuditEvents.List(l.ctx, f)
	if err != nil {
		return nil, status.Error(codes.Internal, "query audit events failed")
	}
	return query.ToListEventsResponse(page), nil
}

func (l *AuditQueryLogic) GetEvent(in *logcenter.GetEventRequest) (*logcenter.AuditEvent, error) {
	f, err := scopedFilter(map[string]string{"eventId": strconv.FormatInt(in.GetEventId(), 10), "siteCode": in.GetSiteCode(), "eventType": in.GetEventType()}, in.GetCallerRealm(), in.GetCallerSiteCode())
	if err != nil {
		return nil, err
	}
	if l.svcCtx.AuditLookup == nil {
		return nil, status.Error(codes.Unavailable, "audit query unavailable")
	}
	f.Size = 1
	page, err := l.svcCtx.AuditLookup.List(l.ctx, f)
	if err != nil {
		return nil, status.Error(codes.Internal, "get audit event failed")
	}
	if len(page.Items) == 0 {
		return nil, status.Error(codes.NotFound, "event not found")
	}
	return query.ToListEventsResponse(page).Items[0], nil
}

func (l *AuditQueryLogic) SummarizeEvents(in *logcenter.SummarizeEventsRequest) (*logcenter.SummarizeEventsResponse, error) {
	scope, err := scopedFilter(map[string]string{"siteCode": in.GetSiteCode()}, in.GetCallerRealm(), in.GetCallerSiteCode())
	if err != nil {
		return nil, err
	}
	if l.svcCtx.AuditSummary == nil {
		return nil, status.Error(codes.Unavailable, "audit query unavailable")
	}
	from, to := time.UnixMilli(in.GetFromUnixMs()).UTC(), time.UnixMilli(in.GetToUnixMs()).UTC()
	if in.GetFromUnixMs() <= 0 || !from.Before(to) || to.Year() > 9999 || to.After(from.AddDate(1, 0, 0)) {
		return nil, status.Error(codes.InvalidArgument, "summary requires a positive time range of at most one year")
	}
	switch in.GetKind() {
	case logcenter.AuditSummaryKind_AGENTS_BY_IP, logcenter.AuditSummaryKind_AGENTS_BY_DEVICE, logcenter.AuditSummaryKind_LOGIN_OUTCOME_BY_DAY, logcenter.AuditSummaryKind_BEHAVIOR_BY_ACTION:
	default:
		return nil, status.Error(codes.InvalidArgument, "unsupported audit summary")
	}
	result, err := l.svcCtx.AuditSummary.Summarize(l.ctx, scope.SiteCode, from, to, in.GetKind())
	if err != nil {
		return nil, status.Error(codes.Internal, "summarize audit events failed")
	}
	return result, nil
}
