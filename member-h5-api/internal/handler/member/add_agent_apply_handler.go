// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package member

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"oa.98ent.com/p9/member-h5-api/internal/logic/member"
	"oa.98ent.com/p9/member-h5-api/internal/response"
	"oa.98ent.com/p9/member-h5-api/internal/svc"
	"oa.98ent.com/p9/member-h5-api/internal/types"
)

func AddAgentApplyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AddAgentApplyRequest
		if err := httpx.Parse(r, &req); err != nil {
			response.Error(r.Context(), w, err)
			return
		}

		l := member.NewAddAgentApplyLogic(r.Context(), svcCtx)
		resp, err := l.AddAgentApply(&req)
		if err != nil {
			response.Error(r.Context(), w, err)
		} else {
			response.Success(r.Context(), w, resp)
		}
	}
}
