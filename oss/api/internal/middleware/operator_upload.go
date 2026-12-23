package middleware

import (
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
)

const (
	operatorAuthScopeHeader = "X-OSS-Auth-Scope"
	operatorAuthScope       = "operator"
	operatorUploadPath      = "/p9/oss/file/upload"
	operatorResolvePath     = "/p9/oss/url/detail"
)

// OperatorUploadAuth 为分站上传和图片引用校验构造独立鉴权链，不回退到总站Core。
func OperatorUploadAuth(configured bool, jwt, actionLog, authority rest.Middleware) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		verifyIdentity := func(w http.ResponseWriter, r *http.Request) {
			claims := ctxdata.ClaimsFromCtx(r.Context())
			if claims == nil || claims.UserID <= 0 || !claims.UserType.IsOperator() ||
				claims.OperatorCode == "" || claims.IsPlatform || claims.TokenType != ctxdata.TokenTypeAccess {
				httpx.ErrorCtx(r.Context(), w, xerr.Forbidden("operator access token is required"))
				return
			}
			actionLog(authority(next))(w, r)
		}
		authenticated := jwt(verifyIdentity)
		return func(w http.ResponseWriter, r *http.Request) {
			if !configured {
				httpx.ErrorCtx(r.Context(), w, xerr.Err(http.StatusServiceUnavailable, "operator_core_rpc is not configured"))
				return
			}
			authenticated(w, r)
		}
	}
}

// SelectUploadAuth 仅允许明确标识的上传及图片引用校验请求使用分站鉴权。
// 请求头只选择验证方，不提供身份；身份和权限必须由对应 Core 验证。
func SelectUploadAuth(defaultAuth, operatorAuth rest.Middleware) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		defaultHandler := defaultAuth(next)
		operatorHandler := operatorAuth(next)
		return func(w http.ResponseWriter, r *http.Request) {
			scope := r.Header.Get(operatorAuthScopeHeader)
			if scope == "" {
				defaultHandler(w, r)
				return
			}
			if scope != operatorAuthScope || !operatorResourceRequest(r) {
				httpx.ErrorCtx(r.Context(), w, xerr.BadRequest("unsupported OSS authentication scope"))
				return
			}
			operatorHandler(w, r)
		}
	}
}

// operatorResourceRequest 限定分站认证入口；GET必须指定scene，交给Resolve核对图片和站点归属。
func operatorResourceRequest(r *http.Request) bool {
	if r.Method == http.MethodPost && r.URL.Path == operatorUploadPath {
		return true // 保留原CSV等普通文件上传，不增加图片专用参数。
	}
	return r.Method == http.MethodGet && r.URL.Path == operatorResolvePath &&
		strings.TrimSpace(r.URL.Query().Get("scene")) != ""
}
