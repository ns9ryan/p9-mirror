// Package cq9 wires CQ9's wallet routes to internal/logic/cq9.
package cq9

import (
	"net/http"
	"strings"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/cq9"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// Fallback is the handler for a uri or method no route answers. Under /cq9 CQ9 gets its own "method not allowed" body (HTTP 200);
// anywhere else the plain status.
func Fallback(status int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/cq9") {
			httpx.OkJsonCtx(r.Context(), w, logic.MethodNotAllowedBody())
			return
		}
		http.Error(w, http.StatusText(status), status)
	})
}

func CheckPlayerHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9AccountReq](sc, logic.BadBody, logic.CheckPlayer)
}

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9AccountReq](sc, logic.BadBody, logic.Balance)
}

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9FormReq](sc, logic.BadBody, logic.Bet)
}

func EndRoundHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9FormReq](sc, logic.BadBody, logic.EndRound)
}

func RolloutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9FormReq](sc, logic.BadBody, logic.Rollout)
}

func TakeAllHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9FormReq](sc, logic.BadBody, logic.TakeAll)
}

func RollinHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9FormReq](sc, logic.BadBody, logic.Rollin)
}

func DebitHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9FormReq](sc, logic.BadBody, logic.Debit)
}

func CreditHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9FormReq](sc, logic.BadBody, logic.Credit)
}

func PayoffHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9FormReq](sc, logic.BadBody, logic.Payoff)
}

func RefundHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9FormReq](sc, logic.BadBody, logic.Refund)
}

func BatchBetsHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9JsonReq](sc, logic.BadBody, logic.BatchBets)
}

func RefundsHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9JsonReq](sc, logic.BadBody, logic.Refunds)
}

func CancelHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9JsonReq](sc, logic.BadBody, logic.Cancel)
}

func WinsHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9JsonReq](sc, logic.BadBody, logic.Wins)
}

func AmendsHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9JsonReq](sc, logic.BadBody, logic.Amends)
}

func AmendHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Cq9JsonReq](sc, logic.BadBody, logic.Amend)
}
