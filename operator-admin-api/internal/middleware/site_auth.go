package middleware

import (
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/common/utils"
	"oa.98ent.com/p9/common/xerr"
	coreI18n "oa.98ent.com/p9/core/common/i18n"
	coremiddleware "oa.98ent.com/p9/core/common/middleware"
)

// NewSiteAuth 使用本站Core校验站点设置请求的身份及权限，返回统一的站点错误响应。
func NewSiteAuth(auth coremiddleware.Client) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// 认证结果及站点配置响应不得缓存，避免复用其他登录身份的响应。
			w.Header().Set("Cache-Control", "no-store")
			if auth == nil {
				response.FailCtx(r.Context(), w, xerr.Err(http.StatusServiceUnavailable, "Service Unavailable"))
				return
			}
			// 认证和权限在请求时调用Core，失败不进入业务Logic，不改变原服务启动。
			authenticated, err := authenticateSiteRequest(auth, r)
			if err != nil {
				response.FailCtx(r.Context(), w, siteAuthError(r, err))
				return
			}
			next(w, authenticated)
		}
	}
}

// siteAuthError 保留认证依赖的失败状态，内部原因只写日志，响应交给现有公共组件。
func siteAuthError(request *http.Request, err error) error {
	converted := response.FromError(err)
	httpStatus := converted.Status
	switch status.Code(err) {
	case codes.Unavailable, codes.FailedPrecondition:
		httpStatus = http.StatusServiceUnavailable
	case codes.DeadlineExceeded:
		httpStatus = http.StatusGatewayTimeout
	case codes.Canceled:
		httpStatus = http.StatusRequestTimeout
	case codes.Aborted:
		httpStatus = http.StatusConflict
	}
	if httpStatus >= http.StatusInternalServerError {
		logx.WithContext(request.Context()).Errorw("校验站点登录身份或权限失败", logx.Field("error", err.Error()))
		return xerr.Err(httpStatus, http.StatusText(httpStatus))
	}
	return xerr.Err(httpStatus, converted.Message)
}

// authenticateSiteRequest 沿用Core中间件的令牌、客户端IP和预览只读规则，拒绝无站点身份。
func authenticateSiteRequest(auth coremiddleware.Client, request *http.Request) (*http.Request, error) {
	rawToken := strings.TrimSpace(request.Header.Get("Authorization"))
	if rawToken == "" {
		return nil, xerr.Unauthorized("authorization is required")
	}
	if len(rawToken) > 7 && strings.EqualFold(rawToken[:7], "Bearer ") {
		rawToken = strings.TrimSpace(rawToken[7:])
	}
	ctx := request.Context()
	if ctxdata.ClientIPFromCtx(ctx) == "" {
		ctx = ctxdata.WithClientIP(ctx, utils.ClientIP(request))
	}
	// 调用本站Core检查Token；不签发、刷新或修改同事的Token。
	claims, err := auth.CheckToken(ctx, rawToken)
	if err != nil {
		return nil, err
	}
	if claims != nil && claims.TokenType.IsPreview() && coremiddleware.IsAdminWrite(request.Method, request.URL.Path) {
		return nil, xerr.Forbidden(coreI18n.AuthPreviewReadOnly)
	}
	ctx = ctxdata.WithClaims(ctx, claims)
	ctx = ctxdata.WithRawToken(ctx, rawToken)
	if claims == nil || strings.TrimSpace(claims.OperatorCode) == "" {
		return nil, xerr.Forbidden("login operator is required")
	}
	// 原方法及/operator路径继续作为权限标识，不用前端提供的站点身份覆盖登录身份。
	allowed, err := auth.Enforce(ctx, claims, request.URL.Path, request.Method)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, xerr.Forbidden(coreI18n.Forbidden)
	}
	return request.WithContext(ctx), nil
}
