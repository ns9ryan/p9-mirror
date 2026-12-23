package xpg

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/callback"
	"oa.98ent.com/p9/game-connector/api/internal/logic/xpg"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
)

// A finished round: bet and payout in one call; answers with the new balance
func BetResultHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return callback.Route(svcCtx, xpg.Wallet{}, xpg.BadBody, xpg.BetResult)
}
