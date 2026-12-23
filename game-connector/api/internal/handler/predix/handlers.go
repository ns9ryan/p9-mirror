// Package predix wires Predix's wallet callbacks to internal/logic/predix. Its /wallet/balance and /wallet/bet are shared with
// other vendors, so those two are handed out by action name and picked by host (see handler/hostroute and handler/walletroot);
// the other paths are Predix alone. The signature covers the request path, which the logic cannot see, so every handler stores
// it in the context first.
package predix

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/predix"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	vpx "oa.98ent.com/p9/game-connector/pkg/vendors/predix"
)

// withPath puts the request path in the context.
func withPath(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h(w, r.WithContext(vpx.WithPath(r.Context(), r.URL.Path)))
	}
}

func post[Req any](sc *svc.ServiceContext, bad any, f func(context.Context, *svc.ServiceContext, *Req) any) http.HandlerFunc {
	return withPath(vendorhttp.Post[Req](sc, bad, f))
}

// Actions are Predix's handlers for the shared /wallet/* routes, by the action names those routes use.
func Actions(sc *svc.ServiceContext) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"WalletBalance": post[types.PredixBalanceReq](sc, logic.BadBody, logic.Balance),
		"WalletBet":     post[types.PredixSingleReq](sc, logic.BadBody, logic.Bet),
	}
}

func CancelHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post[types.PredixSingleReq](sc, logic.BadBody, logic.Cancel)
}

func CashoutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post[types.PredixSingleReq](sc, logic.BadBody, logic.Cashout)
}

func SettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post[types.PredixSingleReq](sc, logic.BadBody, logic.Settle)
}

func BatchSettleHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post[types.PredixBatchSettleReq](sc, logic.BadBatchBody, logic.BatchSettle)
}

func BatchVoidHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return post[types.PredixBatchVoidReq](sc, logic.BadBatchBody, logic.BatchVoid)
}
