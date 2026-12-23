// Package spribe wires Spribe's wallet routes to internal/logic/spribe. The signature covers the request URI, which the logic
// cannot see, so each handler stores it in the context first.
package spribe

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/spribe"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	vsp "oa.98ent.com/p9/game-connector/pkg/vendors/spribe"
)

// withURI puts the request URI (path and raw query) in the context.
func withURI(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h(w, r.WithContext(vsp.WithURI(r.Context(), r.URL.RequestURI())))
	}
}

func AuthHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return withURI(vendorhttp.Post[types.SpribeAuthReq](sc, logic.BadBody, logic.Auth))
}

func InfoHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return withURI(vendorhttp.Post[types.SpribeInfoReq](sc, logic.BadBody, logic.Info))
}

func WithdrawHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return withURI(vendorhttp.Post[types.SpribeTxReq](sc, logic.BadBody, logic.Withdraw))
}

func DepositHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return withURI(vendorhttp.Post[types.SpribeTxReq](sc, logic.BadBody, logic.Deposit))
}

func RollbackHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return withURI(vendorhttp.Post[types.SpribeRollbackReq](sc, logic.BadBody, logic.Rollback))
}

func PlayerNotificationHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return withURI(vendorhttp.Post[types.SpribeNotificationReq](sc, logic.BadBody, logic.PlayerNotification))
}
