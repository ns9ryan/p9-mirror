package bogame

import (
	"context"
	"net/http"

	logic "oa.98ent.com/p9/game-connector/api/internal/logic/bogame"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
)

func svcOf(s *svc.ServiceContext) *logic.Service { return logic.New(s.VendorDB) }

// Create adds a game.
func CreateHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.GameCreateReq) (any, error) {
		p := req.Param
		return nil, svcOf(s).Create(ctx, logic.CreateParam{
			CatId: p.CatId, VenId: p.VenId, VenName: p.VenName, VenGameCat: p.VenGameCat, VenGameId: p.VenGameId,
			VenGameKey: p.VenGameKey, VenGameName: p.VenGameName, Img: p.GameImageUrl,
		})
	})
}

// Update changes a game by game_id or ven_game_key.
func UpdateHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.GameUpdateReq) (any, error) {
		p := req.Param
		return nil, svcOf(s).Update(ctx, logic.UpdateParam{
			GameId: p.GameId, Status: p.Status, VenName: p.VenName, VenGameCat: p.VenGameCat, VenGameId: p.VenGameId,
			VenGameKey: p.VenGameKey, VenGameName: p.VenGameName, Img: p.GameImageUrl,
		})
	})
}

// Delete removes games by game_id and/or game_ids.
func DeleteHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.GameDeleteReq) (any, error) {
		ids := append([]int64{}, req.Param.GameIds...)
		if req.Param.GameId > 0 {
			ids = append(ids, req.Param.GameId)
		}
		return nil, svcOf(s).Delete(ctx, ids)
	})
}

// List pages through the games.
func ListHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.ListHandler(func(ctx context.Context, req *types.BoListReq) (*bo.Listing, error) {
		return svcOf(s).List(ctx, req.Condition.PageIndex, req.Condition.PageSize)
	})
}
