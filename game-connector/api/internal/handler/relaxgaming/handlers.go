// Package relaxgaming wires the Relax Gaming (DCS Brand API) wallet routes to internal/logic/relaxgaming.
package relaxgaming

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/relaxgaming"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// HealthHandler answers the unsigned liveness probe: it takes no body, so it does not go through vendorhttp.Post.
func HealthHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st := logic.Health(r.Context(), sc).(vendorhttp.Status)
		httpx.WriteJsonCtx(r.Context(), w, st.Code, st.Body)
	}
}

func LoginHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.RelaxBalanceReq](sc, logic.BadBody, logic.Login)
}

func GetBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.RelaxBalanceReq](sc, logic.BadBody, logic.GetBalance)
}

func WagerHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.RelaxWagerReq](sc, logic.BadBody, logic.Wager)
}

func CancelWagerHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.RelaxCancelWagerReq](sc, logic.BadBody, logic.CancelWager)
}

func AppendWagerHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.RelaxAppendWagerReq](sc, logic.BadBody, logic.AppendWager)
}

func EndWagerHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.RelaxEndWagerReq](sc, logic.BadBody, logic.EndWager)
}

func FreeSpinResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.RelaxFreeSpinResultReq](sc, logic.BadBody, logic.FreeSpinResult)
}

func PromoPayoutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.RelaxPromoPayoutReq](sc, logic.BadBody, logic.PromoPayout)
}
