// Package zhifeng wires Zhifeng's callbacks to internal/logic/zhifeng. Its /wallet/* paths are shared with other
// vendors, so those handlers are handed out by action name and picked by host (see handler/hostroute and
// handler/walletroot); the /sports/* paths are Zhifeng's own.
package zhifeng

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/zhifeng"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func post(sc *svc.ServiceContext, f func(context.Context, *svc.ServiceContext, *types.ZhifengReq) any) http.HandlerFunc {
	return vendorhttp.Post[types.ZhifengReq](sc, logic.BadBody, f)
}

// Actions are Zhifeng's handlers for the shared /wallet/* routes, by the action names those routes use.
func Actions(sc *svc.ServiceContext) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"WalletBalance":    post(sc, logic.Balance),
		"WalletBet":        post(sc, logic.Bet),
		"WalletBetResult":  post(sc, logic.BetResult),
		"WalletRollback":   post(sc, logic.Rollback),
		"WalletAdjustment": post(sc, logic.Adjustment),
		"WalletBetDebit":   post(sc, logic.BetDebit),
		"WalletBetCredit":  post(sc, logic.BetCredit),
	}
}

func SportsBetHandler(sc *svc.ServiceContext) http.HandlerFunc { return post(sc, logic.SportsBet) }

func SportsUpdateBetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post(sc, logic.SportsUpdateBet)
}

func SportsRefundHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post(sc, logic.SportsRefund)
}

func SportsSettledHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post(sc, logic.SportsSettled)
}

func SportsResettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post(sc, logic.SportsResettle)
}

func SportsAdjustmentHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post(sc, logic.SportsAdjustment)
}
