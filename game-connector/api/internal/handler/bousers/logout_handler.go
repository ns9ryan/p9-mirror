package bousers

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/logic/bousers"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
)

// Admin logout; revokes the token
func LogoutHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.UserLogoutReq) (any, error) {
		return bousers.NewLogoutLogic(ctx, svcCtx).Logout(req)
	})
}
