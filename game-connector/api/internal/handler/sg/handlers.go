// Package sg wires SG's wallet routes to internal/logic/sg.
package sg

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/sg"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SgBalanceReq](sc, logic.BadBalanceBody, logic.Balance)
}

func BetResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBetBody, logic.BetResult)
}

// EndHandler answers null whatever the body is (the legacy route did no parsing at all).
func EndHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SgEndReq](sc, nil, logic.End)
}
