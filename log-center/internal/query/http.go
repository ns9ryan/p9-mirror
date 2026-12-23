// 本文件负责审计查询参数解析和站点范围计算。
package query

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/trace"
)

type Claims struct {
	Realm    string `json:"realm"`
	SiteCode string `json:"siteCode"`
}

var sitePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

// OperatorCodeParam 读取分站查询参数并处理旧别名。
func OperatorCodeParam(values url.Values) (string, error) {
	code, legacy := values.Get("operatorCode"), values.Get("siteCode")
	if code != "" && legacy != "" && code != legacy {
		return "", errors.New("operatorCode and siteCode must match")
	}
	if code == "" {
		code = legacy
	}
	if code != "" && !sitePattern.MatchString(code) {
		return "", errors.New("invalid operatorCode")
	}
	return code, nil
}

// scopedSite 根据身份和请求参数确定允许访问的站点。
func scopedSite(claims *Claims, requested string) (string, bool) {
	if claims.Realm == "PLATFORM" {
		return requested, true
	}
	if requested != "" && requested != claims.SiteCode {
		return "", false
	}
	return claims.SiteCode, true
}

// parseID 解析并校验请求中的审计事件 ID。
func parseID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		return 0, errors.New("invalid eventId")
	}
	return id, nil
}

// parseFilter 将请求参数解析为经过校验的审计筛选条件。
func parseFilter(q url.Values) (Filter, error) {
	filter := Filter{Page: 1, Size: 20, ActorID: q.Get("actorId"), TargetID: q.Get("targetId"), Status: q.Get("status"), TraceID: q.Get("traceId")}
	filter.Realm, filter.EventType = q.Get("realm"), q.Get("eventType")
	filter.Account, filter.ClientIP, filter.UDID = q.Get("account"), q.Get("clientIp"), q.Get("udid")
	if filter.Account != "" {
		if filter.EventType != "" && filter.EventType != "LOGIN" {
			return Filter{}, errors.New("account requires LOGIN events")
		}
		filter.EventType = "LOGIN"
	}
	if filter.ClientIP != "" {
		addr, err := netip.ParseAddr(filter.ClientIP)
		if err != nil || addr.Zone() != "" {
			return Filter{}, errors.New("invalid clientIp")
		}
		filter.ClientIP = addr.Unmap().String()
	}
	filter.MenuCode, filter.ModuleCode, filter.ActionKey = q.Get("menuCode"), q.Get("moduleCode"), q.Get("actionKey")
	if filter.Realm != "" && filter.Realm != "PLATFORM" && filter.Realm != "OPERATOR" && filter.Realm != "AGENT" && filter.Realm != "MEMBER" {
		return Filter{}, errors.New("invalid realm")
	}
	if filter.EventType != "" && filter.EventType != "OPERATION" && filter.EventType != "LOGIN" && filter.EventType != "BEHAVIOR" {
		return Filter{}, errors.New("invalid eventType")
	}
	for _, code := range []string{filter.MenuCode, filter.ModuleCode, filter.ActionKey} {
		if code != "" && !sitePattern.MatchString(code) {
			return Filter{}, errors.New("invalid menuCode, moduleCode or actionKey")
		}
	}
	var err error
	if raw := q.Get("from"); raw != "" {
		filter.From, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil || filter.From.UTC().Year() < 1 || filter.From.UTC().Year() > 9999 || filter.From.Nanosecond()%1_000_000 != 0 {
			return Filter{}, errors.New("invalid from timestamp")
		}
	}
	if raw := q.Get("to"); raw != "" {
		filter.To, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil || filter.To.UTC().Year() < 1 || filter.To.UTC().Year() > 9999 || filter.To.Nanosecond()%1_000_000 != 0 {
			return Filter{}, errors.New("invalid to timestamp")
		}
	}
	if !filter.From.IsZero() && !filter.To.IsZero() && !filter.From.Before(filter.To) {
		return Filter{}, errors.New("from must precede to")
	}
	if raw := q.Get("catalogId"); raw != "" {
		filter.CatalogID, err = parseID(raw)
		if err != nil {
			return Filter{}, errors.New("invalid catalogId")
		}
	}
	if raw := q.Get("eventId"); raw != "" {
		filter.EventID, err = parseID(raw)
		if err != nil {
			return Filter{}, err
		}
	}
	if filter.TraceID != "" {
		id, err := trace.TraceIDFromHex(filter.TraceID)
		if err != nil {
			return Filter{}, errors.New("invalid traceId")
		}
		filter.TraceID = id.String()
	}
	if filter.Status != "" && filter.Status != "SUCCESS" && filter.Status != "FAILED" && filter.Status != "UNKNOWN" {
		return Filter{}, errors.New("invalid status")
	}
	if len(filter.ActorID) > 128 || len(filter.TargetID) > 128 {
		return Filter{}, errors.New("invalid actorId or targetId")
	}
	for _, value := range []struct {
		key string
		dst *int
		max int
	}{{"page", &filter.Page, 10000}, {"pageSize", &filter.Size, 100}} {
		if raw := q.Get(value.key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > value.max {
				return Filter{}, errors.New("invalid " + value.key)
			}
			*value.dst = n
		}
	}
	return filter, nil
}
