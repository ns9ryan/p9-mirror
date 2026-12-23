// Package sevenstar wires SevenStar's wallet route to internal/logic/sevenstar.
package sevenstar

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/sevenstar"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func TransferHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.SevenstarReq](sc, logic.BadBody, logic.Transfer)
}
