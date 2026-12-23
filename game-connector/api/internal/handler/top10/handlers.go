// Package top10 wires TOP 10's wallet callbacks to internal/logic/top10.
package top10

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/top10"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10BalanceReq](sc, logic.BadBody, logic.Balance)
}

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10BetReq](sc, logic.BadBody, logic.Bet)
}

func SettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10SettleReq](sc, logic.BadBody, logic.Settle)
}

func CancelHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10CancelReq](sc, logic.BadBody, logic.Cancel)
}

func BetNSettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10BetNSettleReq](sc, logic.BadBody, logic.BetNSettle)
}

func CancelBetNSettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10CancelReq](sc, logic.BadBody, logic.CancelBetNSettle)
}

func TransferInHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10TransferReq](sc, logic.BadBody, logic.TransferIn)
}

func TransferOutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10TransferReq](sc, logic.BadBody, logic.TransferOut)
}

func FreeGameHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10FreeGameReq](sc, logic.BadBody, logic.FreeGame)
}

func RoundResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10RoundResultReq](sc, logic.BadBody, logic.RoundResult)
}

func BatchBetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10BatchBetReq](sc, logic.BadBody, logic.BatchBet)
}

func BatchSettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10BatchSettleReq](sc, logic.BadBody, logic.BatchSettle)
}

func BatchCancelHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10BatchCancelReq](sc, logic.BadBody, logic.BatchCancel)
}

func GiftHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.Top10GiftReq](sc, logic.BadBody, logic.Gift)
}
