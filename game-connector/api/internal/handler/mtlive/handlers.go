// Package mtlive wires MT Live's wallet callbacks to internal/logic/mtlive. The call is a form whose "msg" is encrypted and the
// answer is encrypted text, so none of it goes through the JSON handler of vendorhttp.
package mtlive

import (
	"context"
	"net/http"

	logic "oa.98ent.com/p9/game-connector/api/internal/logic/mtlive"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
)

func handle(sc *svc.ServiceContext, fn func(ctx context.Context, sc *svc.ServiceContext, msg string) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := fn(r.Context(), sc, r.PostFormValue("msg"))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(out))
	}
}

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc { return handle(sc, logic.Balance) }

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc { return handle(sc, logic.Bet) }

func CancelBetHandler(sc *svc.ServiceContext) http.HandlerFunc { return handle(sc, logic.CancelBet) }

func BetResultHandler(sc *svc.ServiceContext) http.HandlerFunc { return handle(sc, logic.BetResult) }

func ReBetResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return handle(sc, logic.ReBetResult)
}

func GiftHandler(sc *svc.ServiceContext) http.HandlerFunc { return handle(sc, logic.Gift) }
