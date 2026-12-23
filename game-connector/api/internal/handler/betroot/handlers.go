// Package betroot serves the unprefixed paths of the Betby-style vendors: GET /ping and GET /balance.
package betroot

import (
	"net/http"
	"time"

	"oa.98ent.com/p9/game-connector/api/internal/handler/hostroute"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorroutes"
	"oa.98ent.com/p9/game-connector/api/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// PingHandler is the heartbeat Betby polls.
func PingHandler(_ *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		httpx.OkJsonCtx(r.Context(), w, map[string]int64{"timestamp": time.Now().Unix()})
	}
}

func BalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return hostroute.Dispatch(vendorroutes.Table(sc), "Balance")
}

// TransferHandler is POST /transfer, shared by CFA88 and TFGaming. TFGaming has it when the host says so; every
// other host is CFA88 (the legacy rule).
func TransferHandler(sc *svc.ServiceContext) http.HandlerFunc {
	table := vendorroutes.Table(sc)
	return func(w http.ResponseWriter, r *http.Request) {
		host := r.Header.Get("X-Forwarded-Host")
		if host == "" {
			host = r.Host
		}
		if hostroute.Key(host) == "tfgaming.vendor" {
			hostroute.Dispatch(table, "Transfer").ServeHTTP(w, r)
			return
		}
		table["cfa88.vendor"]["Transfer"](w, r)
	}
}
