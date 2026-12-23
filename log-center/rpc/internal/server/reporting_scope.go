// 本文件负责上报来源与站点约束。
package server

import (
	"context"
	"fmt"
	"regexp"

	"oa.98ent.com/p9/log-center/rpc/internal/config"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var serviceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

// ReportingScope 为审计上报请求校验来源及站点范围。
// ReportingScope validates request sources and sites on the loopback reporting endpoint.
func ReportingScope(configured map[string]config.ReporterConf, enabled bool) (grpc.UnaryServerInterceptor, error) {
	if enabled && len(configured) == 0 {
		return nil, fmt.Errorf("enabled reporting requires at least one reporter")
	}
	sites := make(map[string]string, len(configured))
	for name, c := range configured {
		if !serviceName.MatchString(name) || (c.SiteCode != "" && !serviceName.MatchString(c.SiteCode)) {
			return nil, fmt.Errorf("invalid reporter configuration for %q", name)
		}
		sites[name] = c.SiteCode
	}

	allowed := func(event *logcenter.ReportEventRequest) bool {
		site, known := sites[event.GetSource()]
		return known && (site == "" || event.GetSiteCode() == site)
	}
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		if !enabled {
			return next(ctx, req)
		}
		denied := status.Error(codes.PermissionDenied, "event source or site outside reporter scope")
		switch in := req.(type) {
		case *logcenter.ReserveEventIdsRequest:
			if _, known := sites[in.GetSource()]; !known {
				return nil, denied
			}
		case *logcenter.ReportEventRequest:
			if !allowed(in) {
				return nil, denied
			}
		case *logcenter.BatchReportEventsRequest:
			events := in.GetEvents()
			if len(events) > 0 {
				source := events[0].GetSource()
				for _, event := range events {
					if event.GetSource() != source || !allowed(event) {
						return nil, denied
					}
				}
			}
		}
		return next(ctx, req)
	}, nil
}
