package bovendorconfig

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/logic/bovendorconfig"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
)

// Page through vendor configs, newest first
func ListHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return bo.ListHandler(func(ctx context.Context, req *types.BoListReq) (*bo.Listing, error) {
		return bovendorconfig.NewListLogic(ctx, svcCtx).List(req)
	})
}
