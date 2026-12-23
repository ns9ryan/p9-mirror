// Package vg wires VG's wallet routes to internal/logic/vg.
package vg

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/vg"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.VgReq](sc, logic.BadBody, logic.Balance)
}

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.Bet)
}

func WinHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.Win)
}

func CancelHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.Cancel)
}

func ResettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.Resettle)
}
