// Package lucifergaming wires LuciferGaming's callbacks to internal/logic/lucifergaming. Its /wallet/* paths are shared with other
// vendors, so the handlers are handed out by action name and picked by host (see handler/hostroute and handler/walletroot).
package lucifergaming

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/lucifergaming"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func post(sc *svc.ServiceContext, f func(context.Context, *svc.ServiceContext, *types.LuciferReq) any) http.HandlerFunc {
	return vendorhttp.Post[types.LuciferReq](sc, logic.BadBody(), f)
}

// Actions are LuciferGaming's handlers for the shared /wallet/* routes, by the action names those routes use.
func Actions(sc *svc.ServiceContext) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"WalletBalance":        post(sc, logic.WalletBalance),
		"WalletBet":            post(sc, logic.WalletBet),
		"WalletBetResult":      post(sc, logic.WalletBetResult),
		"WalletRollback":       post(sc, logic.WalletRollback),
		"WalletAdjustment":     post(sc, logic.WalletAdjustment),
		"WalletBatchOperation": post(sc, logic.WalletBatchOperation),
	}
}
