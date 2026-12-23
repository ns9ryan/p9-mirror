// Package heibao wires Heibao's settlement callback to internal/logic/heibao.
package heibao

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/heibao"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// TransferHandler is POST /heibao/transfer.
func TransferHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.HeibaoReq](sc, logic.BadBody, logic.Transfer)
}
