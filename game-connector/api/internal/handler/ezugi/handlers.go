// Package ezugi wires Ezugi's wallet routes to internal/logic/ezugi.
package ezugi

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/ezugi"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

func AuthHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.EzugiReq](sc, logic.BadBody, logic.Auth)
}

func CreditHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.EzugiReq](sc, logic.BadBody, logic.Credit)
}

func DebitHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.EzugiReq](sc, logic.BadBody, logic.Debit)
}

func RollbackHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.EzugiReq](sc, logic.BadBody, logic.Rollback)
}

func HealthHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.EzugiReq](sc, logic.BadBody, logic.Health)
}

func GetTokenHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return vendorhttp.Post[types.EzugiReq](sc, logic.BadBody, logic.GetToken)
}
