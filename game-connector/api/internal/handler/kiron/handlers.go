// Package kiron wires the QT Platform (Kiron) wallet routes to internal/logic/kiron.
package kiron

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/kiron"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func VerifySessionHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.KironAccountReq](sc, logic.BadBody, logic.VerifySession)
}

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.KironAccountReq](sc, logic.BadBody, logic.Balance)
}

func TransactionHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.KironBodyReq](sc, logic.BadBody, logic.Transaction)
}

func RollbackHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.KironBodyReq](sc, logic.BadBody, logic.Rollback)
}

func RewardsHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.KironBodyReq](sc, logic.BadBody, logic.Rewards)
}

// RewardsAliasHandler is the same call on /rewards, the URL registered with QT.
func RewardsAliasHandler(sc *svc.ServiceContext) http.HandlerFunc { return RewardsHandler(sc) }
