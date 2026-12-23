// Package dblive wires DBLive's wallet routes to internal/logic/dblive.
package dblive

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/dblive"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func GetBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DbliveReq](sc, logic.BadBody, logic.GetBalance)
}

func GetBatchBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DbliveReq](sc, logic.BadBody, logic.GetBatchBalance)
}

func BetConfirmHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DbliveReq](sc, logic.BadBody, logic.BetConfirm)
}

func BetCancelHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DbliveReq](sc, logic.BadBody, logic.BetCancel)
}

func GamePayoutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DbliveReq](sc, logic.BadBody, logic.GamePayout)
}

func ActivityPayoutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DbliveReq](sc, logic.BadBody, logic.ActivityPayout)
}

func PlayerBettingHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DbliveReq](sc, logic.BadBody, logic.PlayerBetting)
}

func ActivityRebateHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DbliveReq](sc, logic.BadBody, logic.ActivityRebate)
}
