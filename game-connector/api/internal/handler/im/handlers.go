// Package im wires IM's wallet routes to internal/logic/im. The calls are read by the logic itself (it needs the headers and the path of
// the signed KeyAuth call), so these handlers pass the raw request on instead of binding a request type.
package im

import (
	"context"
	"io"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/im"
	"oa.98ent.com/p9/game-connector/api/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func raw(sc *svc.ServiceContext, fn func(ctx context.Context, sc *svc.ServiceContext, in logic.Input) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		var out any
		if err != nil {
			out = logic.BadBody()
		} else {
			out = fn(r.Context(), sc, logic.Input{Body: body, Header: r.Header, Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery})
		}
		if st, ok := out.(vendorhttp.Status); ok {
			httpx.WriteJsonCtx(r.Context(), w, st.Code, st.Body)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, out)
	}
}

func GetBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.GetBalance) }
func PlaceBetHandler(sc *svc.ServiceContext) http.HandlerFunc   { return raw(sc, logic.PlaceBet) }
func SettleBetHandler(sc *svc.ServiceContext) http.HandlerFunc  { return raw(sc, logic.SettleBet) }
func RefundHandler(sc *svc.ServiceContext) http.HandlerFunc     { return raw(sc, logic.Refund) }
func FreeRoundPlaceBetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.FreeRoundPlaceBet)
}
func FreeRoundWinResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.FreeRoundWinResult)
}
func FreezeWithdrawalHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.FreezeWithdrawal)
}
func GetApprovalHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.GetApproval) }
func GetKeyHandler(sc *svc.ServiceContext) http.HandlerFunc      { return raw(sc, logic.GetKey) }
func KeyAuthHandler(sc *svc.ServiceContext) http.HandlerFunc     { return raw(sc, logic.KeyAuth) }
