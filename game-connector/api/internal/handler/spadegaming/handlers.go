// Package spadegaming wires SpadeGaming's one-wallet endpoint to internal/logic/spadegaming.
package spadegaming

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/spadegaming"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// SeamlessHandler is POST /spadegaming; the operation is in the API header.
func SeamlessHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SpadegamingReq](sc, logic.BadBody, logic.Seamless)
}
