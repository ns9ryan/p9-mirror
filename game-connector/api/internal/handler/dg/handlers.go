// Package dg wires DG's wallet routes to internal/logic/dg.
package dg

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/dg"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.DgBalanceReq](sc, logic.BadBody, logic.Balance)
}

func DebitHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route[types.DgDebitReq, *types.DgDebitReq](sc, logic.Wallet[types.DgDebitReq]{}, logic.BadBody, logic.Debit)
}

func CreditHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route[types.DgCreditReq, *types.DgCreditReq](sc, logic.Wallet[types.DgCreditReq]{}, logic.BadBody, logic.Credit)
}
