// Package jili wires JILI's wallet routes to internal/logic/jili.
package jili

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/jili"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func AuthHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.JiliReq](sc, logic.BadBody, logic.Auth)
}

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.JiliReq](sc, logic.BadBody, logic.Bet)
}

func CancelBetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.JiliReq](sc, logic.BadBody, logic.CancelBet)
}

func SessionBetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.JiliReq](sc, logic.BadBody, logic.SessionBet)
}

func CancelSessionBetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.JiliReq](sc, logic.BadBody, logic.CancelSessionBet)
}
