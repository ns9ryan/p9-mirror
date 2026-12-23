// Package win568 wires 568WIN's wallet routes to internal/logic/win568.
package win568

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/win568"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func GetBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Win568Req](sc, logic.BadBody, logic.GetBalance)
}

func DeductHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Win568Req](sc, logic.BadBody, logic.Deduct)
}

func SettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Win568Req](sc, logic.BadBody, logic.Settle)
}

func RollbackHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Win568Req](sc, logic.BadBody, logic.Rollback)
}

func CancelHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Win568Req](sc, logic.BadBody, logic.Cancel)
}

func BonusHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Win568Req](sc, logic.BadBody, logic.Bonus)
}

func GetBetStatusHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Win568Req](sc, logic.BadBody, logic.GetBetStatus)
}

func ReturnStakeHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Win568Req](sc, logic.BadBody, logic.ReturnStake)
}
