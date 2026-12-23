// Package tcg wires TC-Gaming's wallet URL to internal/logic/tcg.
package tcg

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/tcg"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func DispatchHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.TcgReq](sc, logic.BadBody, logic.Dispatch)
}
