package bovendorconfig

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/logic/bovendorconfig"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
)

// Delete one or several vendor configs by id
func DeleteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.BoDeleteReq) (any, error) {
		return bovendorconfig.NewDeleteLogic(ctx, svcCtx).Delete(req)
	})
}
