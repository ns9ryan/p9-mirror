package bogamecategory

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
	"oa.98ent.com/p9/game-connector/pkg/bowide"
)

func svcOf(s *svc.ServiceContext) *bowide.Service { return bowide.New(bowide.Category, s.VendorDB) }

// Create adds a game category.
func CreateHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.GameCategoryReq) (any, error) {
		p, err := bowide.ToParams(req.Param)
		if err != nil {
			return nil, err
		}
		return nil, svcOf(s).Create(ctx, p)
	})
}

// Update changes the non-zero fields of a game category.
func UpdateHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.GameCategoryReq) (any, error) {
		p, err := bowide.ToParams(req.Param)
		if err != nil {
			return nil, err
		}
		return nil, svcOf(s).Update(ctx, p)
	})
}

// Delete removes game categorys by id (a single id and/or a batch).
func DeleteHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.BoDeleteReq) (any, error) {
		ids := append([]int64{}, req.Param.Ids...)
		if req.Param.Id > 0 {
			ids = append(ids, req.Param.Id)
		}
		return nil, svcOf(s).Delete(ctx, ids)
	})
}

// List pages through the game categorys.
func ListHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.ListHandler(func(ctx context.Context, req *types.BoListReq) (*bo.Listing, error) {
		return svcOf(s).List(ctx, req.Condition.PageIndex, req.Condition.PageSize)
	})
}
