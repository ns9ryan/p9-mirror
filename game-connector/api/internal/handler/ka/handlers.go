// Package ka wires KA Gaming's wallet routes to internal/logic/ka.
package ka

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/ka"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func StartHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.KaCommonReq](sc, logic.BadBody, logic.Start)
}

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.KaCommonReq](sc, logic.BadBody, logic.Balance)
}

func PlayHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet[types.KaPlayReq]{Op: "play"}, logic.BadBody, logic.Play)
}

func CreditHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet[types.KaCreditReq]{Op: "credit"}, logic.BadBody, logic.Credit)
}

func RevokeHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet[types.KaRevokeReq]{Op: "revoke"}, logic.BadBody, logic.Revoke)
}

func EndHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.KaCommonReq](sc, logic.BadBody, logic.End)
}
