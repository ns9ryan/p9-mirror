// Package dragongaming wires Dragon Gaming's wallet routes to internal/logic/dragongaming.
package dragongaming

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/dragongaming"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func GetSessionHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DragongamingSessionReq](sc, logic.BadBody, logic.GetSession)
}

func GetBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DragongamingBalanceReq](sc, logic.BadBody, logic.GetBalance)
}

func DebitHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.Debit)
}

func CreditHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.Credit)
}

func RefundHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.Refund)
}
