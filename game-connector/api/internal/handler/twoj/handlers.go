// Package twoj wires 2J's wallet routes to internal/logic/twoj.
package twoj

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/twoj"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.TwojBalanceReq](sc, logic.BadBody, logic.Balance)
}

func ProfileHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.TwojBalanceReq](sc, logic.BadBody, logic.Profile)
}

func TransferHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.TwojTransferReq](sc, logic.BadBody, logic.Transfer)
}

func BatchTransferHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.TwojBatchReq](sc, logic.BadBody, logic.BatchTransfer)
}

func BusinessHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.TwojAnyReq](sc, logic.BadBody, logic.Business)
}
