package authority

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"

	"oa.98ent.com/p9/core/api/internal/logic/authority"
	"oa.98ent.com/p9/core/api/internal/svc"
	"oa.98ent.com/p9/core/api/internal/types"
)

// swagger:route post /core/authority/menu/apis authority GetMenuAPIs
//
// Parameters:
//  + name: body
//    require: true
//    in: body
//    type: GetMenuAPIsReq
//
// Responses:
//  200: []MenuAPIItem

func GetMenuAPIsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.GetMenuAPIsReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		l := authority.NewGetMenuAPIsLogic(r.Context(), svcCtx)
		resp, err := l.GetMenuAPIs(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
