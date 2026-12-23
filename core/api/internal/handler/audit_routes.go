package handler

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest"

	"oa.98ent.com/p9/core/api/internal/handler/log"
	"oa.98ent.com/p9/core/api/internal/svc"
)

func RegisterAuditRoutes(server *rest.Server, serverCtx *svc.ServiceContext) {
	server.AddRoutes(rest.WithMiddlewares([]rest.Middleware{serverCtx.Jwt, serverCtx.Authority},
		rest.Route{Method: http.MethodGet, Path: "/log/audit/events", Handler: log.ListAuditEventsHandler(serverCtx)},
		rest.Route{Method: http.MethodGet, Path: "/log/audit/events/:eventId", Handler: log.GetAuditEventHandler(serverCtx)},
	), rest.WithPrefix("/core"))
}
