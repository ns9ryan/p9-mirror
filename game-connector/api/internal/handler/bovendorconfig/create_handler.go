package bovendorconfig

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/logic/bovendorconfig"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
)

// Create a vendor config; code must be unique
func CreateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.VendorConfigReq) (any, error) {
		return bovendorconfig.NewCreateLogic(ctx, svcCtx).Create(req)
	})
}
