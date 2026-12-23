// Package walletroot serves the /wallet/* paths that the vendors on the OneAPI wallet protocol share (LuciferGaming, and the others as
// they are ported). The vendor is picked by the request host; see handler/hostroute.
package walletroot

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/hostroute"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorroutes"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
)

func dispatch(sc *svc.ServiceContext, action string) http.HandlerFunc {
	return hostroute.Dispatch(vendorroutes.Table(sc), action)
}

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc { return dispatch(sc, "WalletBalance") }

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc { return dispatch(sc, "WalletBet") }

func BetResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return dispatch(sc, "WalletBetResult")
}

func RollbackHandler(sc *svc.ServiceContext) http.HandlerFunc { return dispatch(sc, "WalletRollback") }

func AdjustmentHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return dispatch(sc, "WalletAdjustment")
}

func BetDebitHandler(sc *svc.ServiceContext) http.HandlerFunc { return dispatch(sc, "WalletBetDebit") }

func BetCreditHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return dispatch(sc, "WalletBetCredit")
}

// BatchOperationHandler serves both /wallet/batch_operation and /wallet/batch_operations.
func BatchOperationHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return dispatch(sc, "WalletBatchOperation")
}

func BatchOperationsHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return dispatch(sc, "WalletBatchOperation")
}
