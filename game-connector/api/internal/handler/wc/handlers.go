// Package wc wires WHITECLIFF's wallet routes to internal/logic/wc.
package wc

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/wc"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.WcReq](sc, logic.BadBody, logic.Balance)
}

func DebitHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.WcReq](sc, logic.BadBody, logic.Debit)
}

func CreditHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.WcReq](sc, logic.BadBody, logic.Credit)
}

func BonusHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.WcReq](sc, logic.BadBody, logic.Bonus)
}

func ResettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.WcReq](sc, logic.BadBody, logic.Resettle)
}
