package xpg

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/logic/xpg"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// Player balance, in cents
func BalanceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.XpgBalanceReq
		if err := httpx.Parse(r, &req); err != nil {
			// Legacy body, kept byte for byte: the key really is "account" here (the legacy
			// handler's typo), while bet_result uses "code".
			httpx.OkJsonCtx(r.Context(), w, map[string]any{"account": 210, "message": "INVALID_REQUEST"})
			return
		}
		httpx.OkJsonCtx(r.Context(), w, xpg.NewBalanceLogic(r.Context(), svcCtx).Balance(&req))
	}
}
