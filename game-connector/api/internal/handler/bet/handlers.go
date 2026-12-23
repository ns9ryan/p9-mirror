// Package bet serves /bet/*: the Betby-style callbacks shared by several vendors, picked by host.
package bet

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/hostroute"
	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorroutes"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
)

func route(sc *svc.ServiceContext, action string) http.HandlerFunc {
	return hostroute.Dispatch(vendorroutes.Table(sc), action)
}

func MakeHandler(sc *svc.ServiceContext) http.HandlerFunc       { return route(sc, "BetMake") }
func CommitHandler(sc *svc.ServiceContext) http.HandlerFunc     { return route(sc, "BetCommit") }
func SettlementHandler(sc *svc.ServiceContext) http.HandlerFunc { return route(sc, "BetSettlement") }
func RefundHandler(sc *svc.ServiceContext) http.HandlerFunc     { return route(sc, "BetRefund") }
func WinHandler(sc *svc.ServiceContext) http.HandlerFunc        { return route(sc, "BetWin") }
func LostHandler(sc *svc.ServiceContext) http.HandlerFunc       { return route(sc, "BetLost") }
func DiscardHandler(sc *svc.ServiceContext) http.HandlerFunc    { return route(sc, "BetDiscard") }
func RollbackHandler(sc *svc.ServiceContext) http.HandlerFunc   { return route(sc, "BetRollback") }
