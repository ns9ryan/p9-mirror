// Package btgaming wires BTgaming's wallet routes to internal/logic/btgaming.
package btgaming

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/btgaming"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func GetUserBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.BtgamingReq](sc, logic.BadBody, logic.GetUserBalance)
}

func TransferHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.BtgamingReq](sc, logic.BadBody, logic.Transfer)
}
