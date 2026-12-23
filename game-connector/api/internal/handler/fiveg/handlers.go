// Package fiveg wires 5G's wallet routes to internal/logic/fiveg. They are GETs with the call in the query string, so they do
// not use the JSON handler of vendorhttp: the query is bound, and the answer is whatever the logic returns.
package fiveg

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/fiveg"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// get makes a handler for a route whose query binds to Req; bad is what a query that cannot be bound gets.
func get[Req any](sc *svc.ServiceContext, bad any, fn func(ctx context.Context, sc *svc.ServiceContext, req *Req) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req Req
		if err := httpx.Parse(r, &req); err != nil {
			httpx.OkJsonCtx(r.Context(), w, bad)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, fn(r.Context(), sc, &req))
	}
}

func AuthenticateHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return get[types.FivegAuthReq](sc, logic.BadAuth, logic.Authenticate)
}

func LogoutHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return get[types.FivegTokenReq](sc, logic.BadLogout, logic.Logout)
}

func GetBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return get[types.FivegBalanceReq](sc, logic.BadBalance, logic.GetBalance)
}

func BetHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.BetWallet{}, logic.BadBet, logic.Bet)
}

func ResultHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.ResultWallet{}, logic.BadResult, logic.Result)
}

func RewardHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.RewardWallet{}, logic.BadReward, logic.Reward)
}

func ResultExHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(sc, logic.ResultExWallet{}, logic.BadResultEx, logic.ResultEx)
}
