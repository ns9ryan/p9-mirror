package usertoken

import (
	"net/http"

	logic "oa.98ent.com/p9/game-connector/api/internal/logic/usertoken"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// Betby token for the sportsbook front end
func TokenBetbyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.TokenBetbyReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err) // 200 {code:10001}, as the login route
			return
		}
		httpx.OkJsonCtx(r.Context(), w, logic.TokenBetby(r.Context(), svcCtx, &req))
	}
}
