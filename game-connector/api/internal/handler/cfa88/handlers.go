// Package cfa88 wires CFA88's callbacks to internal/logic/cfa88. CFA88 shares its URLs (GET /balance, POST
// /transfer) with other vendors, so the handlers are handed out by action name and picked by host (see
// handler/hostroute and handler/betroot).
package cfa88

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/cfa88"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// Actions are CFA88's handlers by the action names the shared routes use.
func Actions(sc *svc.ServiceContext) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"Balance":  vendorhttp.Post[types.Cfa88BalanceReq](sc, logic.BadBody, logic.Balance),
		"Transfer": callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.Transfer),
	}
}
