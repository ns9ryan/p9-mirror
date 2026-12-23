package log

import (
	"net/http"
	"strconv"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/api/internal/svc"
	"oa.98ent.com/p9/log-center/sdk"
)

func ListAuditEventsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return auditQueryHandler(s, func(r *http.Request, realm sdk.Realm, site string) (any, error) {
		return s.AuditQuery.ListEvents(r.Context(), realm, site, r.URL.Query())
	})
}

func GetAuditEventHandler(s *svc.ServiceContext) http.HandlerFunc {
	return auditQueryHandler(s, func(r *http.Request, realm sdk.Realm, site string) (any, error) {
		var path struct {
			EventID string `path:"eventId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil {
			return nil, xerr.BadRequest("invalid eventId")
		}
		id, err := strconv.ParseInt(path.EventID, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != path.EventID {
			return nil, xerr.BadRequest("invalid eventId")
		}
		operatorCode, err := sdk.OperatorCodeParam(r.URL.Query())
		if err != nil {
			return nil, xerr.BadRequest(err.Error())
		}
		return s.AuditQuery.GetEvent(r.Context(), realm, site, id, operatorCode)
	})
}

func auditQueryHandler(s *svc.ServiceContext, query func(*http.Request, sdk.Realm, string) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		claims := ctxdata.ClaimsFromCtx(ctx)
		if claims == nil || claims.UserID <= 0 {
			httpx.ErrorCtx(ctx, w, xerr.Unauthorized("common.unauthorized"))
			return
		}
		realm, site := sdk.Platform, ""
		if s.Config.PartnerMode == "on" {
			if claims.IsPlatform || claims.OperatorCode == "" {
				httpx.ErrorCtx(ctx, w, xerr.Forbidden("common.forbidden"))
				return
			}
			realm, site = sdk.Operator, claims.OperatorCode
		} else if !claims.IsPlatform {
			httpx.ErrorCtx(ctx, w, xerr.Forbidden("common.forbidden"))
			return
		}

		if s.AuditQuery == nil {
			httpx.ErrorCtx(ctx, w, xerr.Err(http.StatusServiceUnavailable, "common.serviceUnavailable"))
			return
		}
		result, err := query(r, realm, site)
		if err != nil {
			switch status.Code(err) {
			case codes.InvalidArgument:
				err = xerr.BadRequest(status.Convert(err).Message())
			case codes.PermissionDenied:
				err = xerr.Forbidden("common.forbidden")
			case codes.NotFound:
				err = xerr.NotFound("common.notFound")
			case codes.Unavailable, codes.Unauthenticated, codes.DeadlineExceeded:
				err = xerr.Err(http.StatusServiceUnavailable, "common.serviceUnavailable")
			}
			httpx.ErrorCtx(ctx, w, err)
			return
		}
		httpx.OkJsonCtx(ctx, w, result)
	}
}
