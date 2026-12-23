// Package atg wires ATG's wallet routes to internal/logic/atg.
package atg

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/atg"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.AtgEnvelope](sc, logic.BadBody, logic.Balance)
}

func BettingHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.AtgEnvelope](sc, logic.BadBody, logic.Betting)
}

func SettlementHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.AtgEnvelope](sc, logic.BadBody, logic.Settlement)
}

func RefundHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.AtgEnvelope](sc, logic.BadBody, logic.Refund)
}
