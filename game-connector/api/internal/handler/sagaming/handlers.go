// Package sagaming wires SA Gaming's wallet pushes to internal/logic/sagaming. The body is URL-encoded ciphertext, not JSON, so
// each handler reads it raw and answers the XML the logic builds.
package sagaming

import (
	"context"
	"io"
	"net/http"

	logic "oa.98ent.com/p9/game-connector/api/internal/logic/sagaming"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
)

func handle(sc *svc.ServiceContext, fn func(ctx context.Context, sc *svc.ServiceContext, body []byte) logic.WalletResponse) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		var resp logic.WalletResponse
		if err != nil {
			resp = logic.ReadError()
		} else {
			resp = fn(r.Context(), sc, body)
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(resp.XML())
	}
}

func GetUserBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return handle(sc, logic.GetUserBalance)
}

func PlaceBetHandler(sc *svc.ServiceContext) http.HandlerFunc { return handle(sc, logic.PlaceBet) }

func PlayerWinHandler(sc *svc.ServiceContext) http.HandlerFunc { return handle(sc, logic.PlayerWin) }

func PlayerLostHandler(sc *svc.ServiceContext) http.HandlerFunc { return handle(sc, logic.PlayerLost) }

func PlaceBetCancelHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return handle(sc, logic.PlaceBetCancel)
}

func BalanceAdjustmentHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return handle(sc, logic.BalanceAdjustment)
}
