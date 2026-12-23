// 本文件负责审计查询参数及 RPC 响应的转换。
package query

import (
	"net/url"
	"time"

	"oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

// ParseScopedFilter 把 RPC 筛选参数解析为受调用者权限限制的查询条件。
func ParseScopedFilter(filters map[string]string, claims *Claims) (Filter, error) {
	values := make(url.Values, len(filters))
	for key, value := range filters {
		values.Set(key, value)
	}
	requested, err := OperatorCodeParam(values)
	if err != nil {
		return Filter{}, status.Error(codes.InvalidArgument, err.Error())
	}
	site, allowed := scopedSite(claims, requested)
	if !allowed || claims.Realm == "OPERATOR" && values.Get("realm") == "PLATFORM" {
		return Filter{}, status.Error(codes.PermissionDenied, "site access denied")
	}
	filter, err := parseFilter(values)
	if err != nil {
		return Filter{}, status.Error(codes.InvalidArgument, err.Error())
	}
	filter.SiteCode = site
	return filter, nil
}

// ToListEventsResponse 把审计事件页转换成 RPC 响应。
func ToListEventsResponse(page Page) *logcenter.ListEventsResponse {
	result := &logcenter.ListEventsResponse{
		Items: make([]*logcenter.AuditEvent, 0, len(page.Items)),
		Page:  int32(page.Page), PageSize: int32(page.PageSize), HasMore: page.HasMore,
	}
	for _, event := range page.Items {
		item := &logcenter.AuditEvent{
			EventId: event.EventID, EventType: event.EventType, SiteCode: event.SiteCode,
			TraceId: event.TraceID, Source: event.Source, Status: event.Status,
			EventTimeUnixMs: event.EventTime.UnixMilli(),
			Realm:           event.Realm, ActorId: event.ActorID, ActionKey: event.ActionKey,
			Ip: event.IP, DurationMs: event.DurationMS, BeforeSnapshot: event.BeforeSnapshot, AfterSnapshot: event.AfterSnapshot,
			ChangeDescription: changeDescription(event),
			MenuCode:          event.MenuCode, ModuleCode: event.ModuleCode,
			CatalogId: event.CatalogID, ActionName: event.ActionName, DescriptionKey: event.DescriptionKey, ActorAccount: event.ActorAccount, ActorType: event.ActorType, FailReason: event.FailReason,
			DeviceType: event.DeviceType, SessionId: event.SessionID, Udid: event.UDID, Location: event.Location, Login: event.Login, Behavior: event.Behavior,
		}
		if event.Display != nil {
			args, _ := structpb.NewStruct(event.Display.Args)
			item.Display = &logcenter.AuditDisplay{Key: event.Display.Key, Args: args}
		}
		if event.Target != nil {
			item.Target = &logcenter.AuditTarget{Type: event.Target.Type, Id: event.Target.ID}
		}
		result.Items = append(result.Items, item)
	}
	return result
}

// FromListEventsResponse 从 RPC 响应恢复 SDK 使用的审计事件页。
func FromListEventsResponse(response *logcenter.ListEventsResponse) Page {
	result := Page{
		Items: make([]Event, 0, len(response.GetItems())),
		Page:  int(response.GetPage()), PageSize: int(response.GetPageSize()), HasMore: response.GetHasMore(),
	}
	for _, item := range response.GetItems() {
		event := Event{
			EventID: item.GetEventId(), EventType: item.GetEventType(), SiteCode: item.GetSiteCode(),
			TraceID: item.GetTraceId(), Source: item.GetSource(), Status: item.GetStatus(),
			EventTime: time.UnixMilli(item.GetEventTimeUnixMs()).UTC(),
			Realm:     item.GetRealm(), ActorID: item.GetActorId(), ActionKey: item.GetActionKey(),
			IP: item.GetIp(), DurationMS: item.GetDurationMs(), BeforeSnapshot: item.GetBeforeSnapshot(), AfterSnapshot: item.GetAfterSnapshot(),
			ChangeDescription: item.GetChangeDescription(),
			MenuCode:          item.GetMenuCode(), ModuleCode: item.GetModuleCode(),
			CatalogID: item.GetCatalogId(), ActionName: item.GetActionName(), DescriptionKey: item.GetDescriptionKey(), ActorAccount: item.GetActorAccount(), ActorType: item.GetActorType(), FailReason: item.GetFailReason(),
			DeviceType: item.GetDeviceType(), SessionID: item.GetSessionId(), UDID: item.GetUdid(), Location: item.GetLocation(), Login: item.GetLogin(), Behavior: item.GetBehavior(),
		}
		if display := item.GetDisplay(); display != nil {
			event.Display = &Display{Key: display.GetKey(), Args: display.GetArgs().AsMap()}
		}
		if target := item.GetTarget(); target != nil {
			event.Target = &Target{Type: target.GetType(), ID: target.GetId()}
		}
		result.Items = append(result.Items, event)
	}
	return result
}
