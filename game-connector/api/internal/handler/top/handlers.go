// Package top wires TOP's wallet callbacks to internal/logic/top. TOP shares its URLs with other
// vendors, so the handlers are handed out by action name and picked by host (see handler/hostroute).
package top

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/top"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// Actions are the handlers of one vendor on the Betby protocol (TOP, Betby) by the action names the shared routes use.
func Actions(sc *svc.ServiceContext, v logic.Vendor) map[string]http.HandlerFunc {
	post := func(f func(context.Context, *svc.ServiceContext, *types.TopPayloadReq) any) http.HandlerFunc {
		return vendorhttp.Post[types.TopPayloadReq](sc, logic.BadBody, f)
	}
	return map[string]http.HandlerFunc{
		"Balance":       post(v.Balance),
		"BetMake":       post(v.BetMake),
		"BetCommit":     post(v.BetCommit),
		"BetSettlement": post(v.BetSettlement),
		"BetRefund":     post(v.BetRefund),
		"BetWin":        post(v.BetWin),
		"BetLost":       post(v.BetLost),
		"BetDiscard":    post(v.BetDiscard),
		"BetRollback":   post(v.BetRollback),
	}
}
