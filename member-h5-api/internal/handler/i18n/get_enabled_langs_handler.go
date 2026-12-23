// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package i18n

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"oa.98ent.com/p9/member-h5-api/internal/logic/i18n"
	"oa.98ent.com/p9/member-h5-api/internal/response"
	"oa.98ent.com/p9/member-h5-api/internal/svc"
)

func GetEnabledLangsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := i18n.NewGetEnabledLangsLogic(r.Context(), svcCtx)
		resp, err := l.GetEnabledLangs()
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			response.Success(r.Context(), w, resp)
		}
	}
}
