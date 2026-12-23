// Package softswiss wires SoftSwiss's wallet routes to internal/logic/softswiss. The signature is checked in the
// logic against the raw body.
package softswiss

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/softswiss"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func RoundBetWinHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsBetWinReq](sc, logic.BadBody, logic.RoundBetWin)
}

func RoundFinishHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsFinishReq](sc, logic.BadBody, logic.RoundFinish)
}

func RoundRollbackHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsRollbackReq](sc, logic.BadBody, logic.RoundRollback)
}

func PlayerBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsBalanceReq](sc, logic.BadBody, logic.PlayerBalance)
}

func FreespinsFinishHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsIssueFinishReq](sc, logic.BadBody, logic.FreespinsFinish)
}

func FreechipsFinishHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsIssueFinishReq](sc, logic.BadBody, logic.FreechipsFinish)
}

func BonusFinishHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsIssueFinishReq](sc, logic.BadBody, logic.BonusFinish)
}

func PromoWinHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsPromoWinReq](sc, logic.BadBody, logic.PromoWin)
}

func PromoBetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsPromoBetReq](sc, logic.BadBody, logic.PromoBet)
}

func PromoPrizeHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsPromoPrizeReq](sc, logic.BadBody, logic.PromoPrize)
}

func PromoRollbackHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsPromoRollbackReq](sc, logic.BadBody, logic.PromoRollback)
}

func IssueHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsIssueReq](sc, logic.BadBody, logic.Issue)
}

func CancelHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SsCancelReq](sc, logic.BadBody, logic.Cancel)
}
