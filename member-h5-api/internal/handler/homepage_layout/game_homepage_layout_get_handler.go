// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package homepage_layout

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"oa.98ent.com/p9/member-h5-api/internal/logic/homepage_layout"
	"oa.98ent.com/p9/member-h5-api/internal/response"
	"oa.98ent.com/p9/member-h5-api/internal/svc"
	"oa.98ent.com/p9/member-h5-api/internal/types"
)

func GameHomepageLayoutGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.GameHomepageLayoutGetReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		// IP 已由 ClientMeta 中间件注入到 context 中
		l := homepage_layout.NewGameHomepageLayoutGetLogic(r.Context(), svcCtx)
		resp, err := l.GameHomepageLayoutGet(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			response.Success(r.Context(), w, resp)
		}
	}
}
