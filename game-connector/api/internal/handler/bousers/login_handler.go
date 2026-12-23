package bousers

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/logic/bousers"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
)

// Admin login; returns the JWT in data.x_jwt_token and the x-jwt-token header
func LoginHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.UserLoginReq) (any, error) {
		return bousers.NewLoginLogic(ctx, svcCtx).Login(req)
	})
}
