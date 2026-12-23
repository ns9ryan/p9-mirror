package resourceupload

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/common/ctxdata"
)

// setAuthScope 按已认证上下文选择分站Core；请求头只负责路由，不代替OSS的身份和权限验证。
func setAuthScope(ctx context.Context, request *http.Request) {
	claims, ok := ctxdata.OperatorClaimsFromCtx(ctx)
	if ok && !claims.IsPlatform && claims.TokenType == ctxdata.TokenTypeAccess {
		request.Header.Set("X-OSS-Auth-Scope", "operator") // 上传和图片引用校验选择同一分站认证入口。
	}
}
