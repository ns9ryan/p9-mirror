// Package tfgaming wires TFGaming's callbacks to internal/logic/tfgaming. Its POST /transfer is shared with CFA88,
// so that handler is handed out by action name and picked by host (see handler/hostroute and handler/betroot).
package tfgaming

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/tfgaming"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// Actions are TFGaming's handlers for the shared routes, by action name.
func Actions(sc *svc.ServiceContext) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{"Transfer": callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.Transfer)}
}

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.TfgamingBalanceReq](sc, logic.BadBody, logic.Balance)
}

func RollbackHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{Rollback: true}, logic.BadBody, logic.Rollback)
}

func TokenValidateHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.TfgamingReq](sc, logic.BadBody, logic.TokenValidate)
}
