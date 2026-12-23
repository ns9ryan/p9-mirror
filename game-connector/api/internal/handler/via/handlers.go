// Package via wires ViA's wallet routes to internal/logic/via.
package via

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/via"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.ViaBalanceReq](sc, logic.BadBody, logic.Balance)
}

func BalanceChangeHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.BalanceChange)
}
