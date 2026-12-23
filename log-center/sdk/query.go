// 本文件负责通过 Log Center RPC 查询审计数据的客户端。
package sdk

import (
	"context"
	"net/url"

	"oa.98ent.com/p9/log-center/internal/query"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type EventPage = query.Page
type AuditEvent = query.Event

// QueryLanguageFilter is the legacy key for the list presentation language.
// Deprecated: audit lists use the location stored on each event.
const QueryLanguageFilter = "lang"

// OperatorCodeParam 读取分站查询参数并处理旧别名。
func OperatorCodeParam(params url.Values) (string, error) {
	return query.OperatorCodeParam(params)
}

type QueryClient struct {
	rpc logcenter.LogCenterClient
}

// NewQueryClient 创建调用 Log Center 内部查询 RPC 的客户端。
func NewQueryClient(rpc logcenter.LogCenterClient) *QueryClient {
	return &QueryClient{rpc: rpc}
}

// ListEvents 将调用方认证中间件确定的范围和筛选参数一起交给审计查询 RPC。
func (c *QueryClient) ListEvents(ctx context.Context, realm Realm, siteCode string, params url.Values) (EventPage, error) {
	filters := make(map[string]string, len(params))
	for key := range params {
		filters[key] = params.Get(key)
	}
	ctx = metadata.NewOutgoingContext(ctx, nil)
	response, err := c.rpc.ListEvents(ctx, &logcenter.ListEventsRequest{
		Filters: filters, CallerRealm: string(realm), CallerSiteCode: siteCode,
	}, grpc.MaxCallRecvMsgSize(8<<20))
	if err != nil {
		return EventPage{}, err
	}
	return query.FromListEventsResponse(response), nil
}

// GetEvent 按事件 ID 和站点范围读取审计详情。
func (c *QueryClient) GetEvent(ctx context.Context, realm Realm, callerSite string, id int64, site string) (AuditEvent, error) {
	return c.GetEventByType(ctx, realm, callerSite, id, site, "")
}

// GetEventByType 按事件 ID、站点和可选事件类型读取详情。
func (c *QueryClient) GetEventByType(ctx context.Context, realm Realm, callerSite string, id int64, site, eventType string) (AuditEvent, error) {
	ctx = metadata.NewOutgoingContext(ctx, nil)
	response, err := c.rpc.GetEvent(ctx, &logcenter.GetEventRequest{
		EventId: id, SiteCode: site, EventType: eventType, CallerRealm: string(realm), CallerSiteCode: callerSite,
	}, grpc.MaxCallRecvMsgSize(8<<20))
	if err != nil {
		return AuditEvent{}, err
	}
	return query.FromListEventsResponse(&logcenter.ListEventsResponse{Items: []*logcenter.AuditEvent{response}}).Items[0], nil
}

// SummarizeEvents 读取指定站点和时段的审计统计结果。
func (c *QueryClient) SummarizeEvents(ctx context.Context, req *logcenter.SummarizeEventsRequest) (*logcenter.SummarizeEventsResponse, error) {
	return c.rpc.SummarizeEvents(metadata.NewOutgoingContext(ctx, nil), req)
}
