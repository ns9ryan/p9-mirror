// Package cp wires CP's wallet routes to internal/logic/cp.
package cp

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/cp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceGetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.CpRequest](sc, logic.BadBalanceBody, logic.BalanceGet)
}

func TransferInOutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.InOut, logic.BadBody, logic.TransferInOut)
}

func TransferOutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Out, logic.BadBody, logic.TransferOut)
}

func TransferInHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.InOut, logic.BadBody, logic.TransferIn)
}

func CancelOutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Cancel, logic.BadBody, logic.CancelOut)
}
