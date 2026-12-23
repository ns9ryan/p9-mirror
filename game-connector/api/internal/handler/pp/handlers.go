// Package pp wires PP's wallet routes to internal/logic/pp. Every route takes the form-encoded call; the hash is
// checked in the logic against the raw body.
package pp

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/pp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func AuthenticateHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.Authenticate)
}

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.Balance)
}

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.Bet)
}

func ResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.Result)
}

func BonusWinHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.BonusWin)
}

func JackpotWinHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.JackpotWin)
}

func PromoWinHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.PromoWin)
}

func AdjustmentHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.Adjustment)
}

func EndRoundHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.EndRound)
}

func RefundHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.Refund)
}

func SessionExpiredHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.PpReq](sc, logic.BadBody, logic.SessionExpired)
}
