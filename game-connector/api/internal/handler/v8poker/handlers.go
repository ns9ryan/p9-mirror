// Package v8poker wires V8 Poker's wallet route to internal/logic/v8poker.
package v8poker

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/v8poker"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func SeamlessHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.V8pokerReq](sc, logic.BadBody, logic.Seamless)
}
