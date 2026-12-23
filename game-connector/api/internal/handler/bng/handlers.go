// Package bng wires BNG's seamless wallet endpoint to internal/logic/bng.
package bng

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/bng"
	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// SeamlessHandler is POST /bng; the command is the body's "name". The caller's IP is read for the allowlist.
func SeamlessHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return middleware.ClientIP(vendorhttp.Post[types.BngReq](sc, logic.BadBody, logic.Seamless))
}
