// Package jdb wires JDB's seamless wallet endpoint to internal/logic/jdb.
package jdb

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/jdb"
	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// CallbackHandler is POST /jdb; the form field x holds the encrypted call. The caller's IP is read for the allowlist.
func CallbackHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return middleware.ClientIP(vendorhttp.Post[types.JdbReq](sc, logic.BadBody, logic.Callback))
}
