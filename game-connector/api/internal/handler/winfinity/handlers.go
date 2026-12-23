// Package winfinity wires Winfinity's wallet route to internal/logic/winfinity. The request body is the JWT itself, not JSON,
// so the body is read here and handed to the logic as text.
package winfinity

import (
	"io"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/winfinity"
	"oa.98ent.com/p9/game-connector/api/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func HandleWinfinityPartnerHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			httpx.WriteJsonCtx(r.Context(), w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": 400, "message": "Failed to read request body"}})
			return
		}
		switch out := logic.Dispatch(r.Context(), sc, string(body)).(type) {
		case vendorhttp.Status:
			httpx.WriteJsonCtx(r.Context(), w, out.Code, out.Body)
		default:
			httpx.OkJsonCtx(r.Context(), w, out)
		}
	}
}
