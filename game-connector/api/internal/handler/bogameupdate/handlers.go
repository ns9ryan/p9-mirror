package bogameupdate

import (
	"context"
	"net/http"

	logic "oa.98ent.com/p9/game-connector/api/internal/logic/bogame"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
)

// The response is {list: <plan>, count: <number of changes>, condition: {0, 0}}, as the legacy routes answered.
func listing(plan *logic.Plan, total int64) *bo.Listing {
	return &bo.Listing{List: plan, Count: total, Page: bo.Condition{}}
}

// Preview shows what the CSV would change.
func PreviewHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.ListHandler(func(ctx context.Context, req *types.GameCsvReq) (*bo.Listing, error) {
		plan, total, err := logic.New(s.VendorDB).Preview(ctx, req.Param.Url)
		if err != nil {
			return nil, err
		}
		return listing(plan, total), nil
	})
}

// Run applies what the CSV changes.
func RunHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.ListHandler(func(ctx context.Context, req *types.GameCsvReq) (*bo.Listing, error) {
		plan, total, err := logic.New(s.VendorDB).Run(ctx, req.Param.Url)
		if err != nil {
			return nil, err
		}
		return listing(plan, total), nil
	})
}
