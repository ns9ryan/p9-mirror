// Package saba wires SABA's wallet routes to internal/logic/saba. The body may be gzip-compressed (Content-Encoding: gzip), and
// each call is an envelope the logic reads itself, so these handlers pass the raw body on instead of binding a request type.
package saba

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"strings"

	logic "oa.98ent.com/p9/game-connector/api/internal/logic/saba"
	"oa.98ent.com/p9/game-connector/api/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func raw(sc *svc.ServiceContext, fn func(ctx context.Context, sc *svc.ServiceContext, body []byte) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var src io.Reader = r.Body
		if strings.Contains(strings.ToLower(r.Header.Get("Content-Encoding")), "gzip") {
			gz, err := gzip.NewReader(r.Body)
			if err != nil {
				// the legacy middleware answered HTTP 400 with this body
				httpx.WriteJsonCtx(r.Context(), w, http.StatusBadRequest, map[string]string{"status": "101", "msg": "Invalid gzip body"})
				return
			}
			defer gz.Close()
			src = gz
		}
		body, err := io.ReadAll(src)
		if err != nil {
			httpx.OkJsonCtx(r.Context(), w, logic.BadBody())
			return
		}
		httpx.OkJsonCtx(r.Context(), w, fn(r.Context(), sc, body))
	}
}

func GetBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.GetBalance) }
func AdjustBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.AdjustBalance)
}
func PlaceBetHandler(sc *svc.ServiceContext) http.HandlerFunc   { return raw(sc, logic.PlaceBet) }
func ConfirmBetHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.ConfirmBet) }
func CancelBetHandler(sc *svc.ServiceContext) http.HandlerFunc  { return raw(sc, logic.CancelBet) }
func PlaceBetParlayHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.PlaceBetParlay)
}
func ConfirmBetParlayHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.ConfirmBetParlay)
}

// Settle, Resettle and Unsettle are one logic: the action in the message tells them apart.
func SettleHandler(sc *svc.ServiceContext) http.HandlerFunc   { return raw(sc, logic.Settle) }
func ResettleHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.Settle) }
func UnsettleHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.Settle) }

func PlaceBet3rdHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.PlaceBet3rd) }
func ConfirmBet3rdHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.ConfirmBet3rd)
}
func PlaceBetEntHandler(sc *svc.ServiceContext) http.HandlerFunc  { return raw(sc, logic.PlaceBetEnt) }
func SettleEntHandler(sc *svc.ServiceContext) http.HandlerFunc    { return raw(sc, logic.SettleEnt) }
func CancelBetEntHandler(sc *svc.ServiceContext) http.HandlerFunc { return raw(sc, logic.CancelBetEnt) }
func GetTicketInfoHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return raw(sc, logic.GetTicketInfo)
}
