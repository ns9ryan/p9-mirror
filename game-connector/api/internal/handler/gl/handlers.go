// Package gl wires GL's wallet endpoint to internal/logic/gl.
package gl

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/gl"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// TransferHandler is POST /gl/transfer: GL's one callback url (the operation is the "method" field).
func TransferHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.GlReq](sc, logic.BadBody, logic.Transfer)
}
