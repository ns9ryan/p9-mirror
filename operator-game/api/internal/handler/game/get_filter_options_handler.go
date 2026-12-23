// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package game

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"oa.98ent.com/p9/operator-game/api/internal/logic/game"
	"oa.98ent.com/p9/operator-game/api/internal/svc"
)

func GetFilterOptionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := game.NewGetFilterOptionsLogic(r.Context(), svcCtx)
		resp, err := l.GetFilterOptions()
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
