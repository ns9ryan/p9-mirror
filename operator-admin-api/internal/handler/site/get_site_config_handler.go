package site

import (
	"net/http"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/operator-admin-api/internal/logic/site"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
)

// GetSiteConfigHandler 查询登录站点配置，站点身份由认证中间件写入上下文。
func GetSiteConfigHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := site.NewGetSiteConfigLogic(r.Context(), svcCtx)
		result, err := l.GetSiteConfig()
		if err != nil {
			response.FailCtx(r.Context(), w, err)
			return
		}
		response.OkCtx(r.Context(), w, result)
	}
}
