// Package wm wires WM's wallet endpoint to internal/logic/wm.
package wm

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/hostroute"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorroutes"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/wm"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// Gateway is the WM endpoint itself.
func Gateway(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.WmReq](sc, logic.BadBody, logic.Gateway)
}

// TransferHandler is POST /wm/transfer.
func TransferHandler(sc *svc.ServiceContext) http.HandlerFunc { return Gateway(sc) }

// RootHandler is POST /, shared with other vendors: it serves WM when the host is wm.vendor.
func RootHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return hostroute.Dispatch(vendorroutes.Table(sc), "Gateway")
}
