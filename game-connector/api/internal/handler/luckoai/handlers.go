// Package luckoai wires LuckoAI's wallet routes to internal/logic/luckoai.
package luckoai

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/luckoai"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.LuckoReq](sc, logic.BadBody, logic.Balance)
}

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.BetWallet{}, logic.BadBody, logic.Bet)
}

func PayoutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.PayoutWallet{}, logic.BadBody, logic.Payout)
}
