// Package digmaan wires Digmaan's wallet routes to internal/logic/digmaan. Each wallet call is served at its bare path
// and with the ".aspx" suffix Digmaan's own docs use.
package digmaan

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/digmaan"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DigmaanBalanceReq](sc, logic.BadBody, logic.Balance)
}

func BalanceAspxHandler(sc *svc.ServiceContext) http.HandlerFunc { return BalanceHandler(sc) }

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.BetWallet{}, logic.BadBody, logic.Bet)
}

func BetAspxHandler(sc *svc.ServiceContext) http.HandlerFunc { return BetHandler(sc) }

func CancelBetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.CancelWallet{}, logic.BadBody, logic.CancelBet)
}

func CancelBetAspxHandler(sc *svc.ServiceContext) http.HandlerFunc { return CancelBetHandler(sc) }

func LaunchPageHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DigmaanLaunchReq](sc, logic.BadBody, logic.LaunchPage)
}
