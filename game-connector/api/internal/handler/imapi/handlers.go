// Package imapi serves IM's wallet callbacks under the second base path, /im/S9/imapi: the same handlers as /im (the key exchange is
// /im only).
package imapi

import (
	"net/http"

	im "oa.98ent.com/p9/game-connector/api/internal/handler/im"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
)

func GetBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc { return im.GetBalanceHandler(sc) }
func PlaceBetHandler(sc *svc.ServiceContext) http.HandlerFunc   { return im.PlaceBetHandler(sc) }
func SettleBetHandler(sc *svc.ServiceContext) http.HandlerFunc  { return im.SettleBetHandler(sc) }
func RefundHandler(sc *svc.ServiceContext) http.HandlerFunc     { return im.RefundHandler(sc) }
func FreeRoundPlaceBetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return im.FreeRoundPlaceBetHandler(sc)
}
func FreeRoundWinResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return im.FreeRoundWinResultHandler(sc)
}
func FreezeWithdrawalHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return im.FreezeWithdrawalHandler(sc)
}
func GetApprovalHandler(sc *svc.ServiceContext) http.HandlerFunc { return im.GetApprovalHandler(sc) }
