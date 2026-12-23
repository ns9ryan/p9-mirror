// Package awc wires AWC's wallet endpoint to internal/logic/awc.
package awc

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/awc"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

// TransferHandler is POST /awc/transfer: AWC's one callback url (the action is inside the message).
func TransferHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.AwcReq](sc, logic.BadBody, logic.Transfer)
}
