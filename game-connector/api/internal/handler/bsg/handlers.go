// Package bsg wires BSG (Backseat)'s wallet routes to internal/logic/bsg.
package bsg

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/bsg"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.BsgBalanceReq](sc, logic.BadBody, logic.Balance)
}

func WithdrawHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.TxWallet{Path: "/bsg/wallet/withdraw", Failure: "withdraw failed"}, logic.BadBody, logic.Withdraw)
}

func DepositHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.TxWallet{Path: "/bsg/wallet/deposit", Failure: "deposit failed"}, logic.BadBody, logic.Deposit)
}

func RollbackHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.RollbackWallet{}, logic.BadBody, logic.Rollback)
}
