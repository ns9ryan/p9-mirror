// Package betcore wires BETCORE's partner routes to internal/logic/betcore. The body of every call is a JWT, not JSON, so these handlers
// read it themselves instead of binding a request type.
package betcore

import (
	"context"
	"io"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/betcore"
	"oa.98ent.com/p9/game-connector/api/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func raw(sc *svc.ServiceContext, fn func(ctx context.Context, sc *svc.ServiceContext, body []byte) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, logic.MaxBody))
		var out any
		if err != nil {
			out = logic.BadBody()
		} else {
			out = fn(r.Context(), sc, body)
		}
		if st, ok := out.(vendorhttp.Status); ok {
			httpx.WriteJsonCtx(r.Context(), w, st.Code, st.Body)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, out)
	}
}

func UsersAuthHandler(sc *svc.ServiceContext) http.HandlerFunc    { return raw(sc, logic.UsersAuth) }
func UsersDataHandler(sc *svc.ServiceContext) http.HandlerFunc    { return raw(sc, logic.UsersData) }
func PaymentsMakeHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.PaymentsMake) }
func PaymentsInfoHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.PaymentsInfo) }
func PaymentsCloseHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.PaymentsClose)
}
func PaymentsMakeListHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.PaymentsMakeList)
}
func CashbackMakeHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.CashbackMake) }
func RollbacksMakeHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.RollbacksMake)
}
