// Package cosmoplay wires Cosmoplay's wallet hooks to internal/logic/cosmoplay.
package cosmoplay

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/cosmoplay"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func AuthCheckHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.CosmoplayReq](sc, logic.BadBody, logic.AuthCheck)
}

func BetResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.BetResult)
}

func WinResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.WinResult)
}

func CancelResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.Wallet{}, logic.BadBody, logic.CancelResult)
}
