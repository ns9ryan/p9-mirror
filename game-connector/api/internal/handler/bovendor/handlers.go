package bovendor

import (
	"context"
	"fmt"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
	"oa.98ent.com/p9/game-connector/pkg/bowide"

	"github.com/zeromicro/go-zero/core/logx"
)

// svcOf builds the service. A vendor update also clears the vendor cache key the legacy gateway
// reads (vendor:id:<id>), so instances still running it see the change at once.
func svcOf(s *svc.ServiceContext) *bowide.Service {
	w := bowide.New(bowide.Vendor, s.VendorDB)
	w.OnUpdated = func(ctx context.Context, id int64) {
		if _, err := s.Redis.DelCtx(ctx, fmt.Sprintf("vendor:id:%d", id)); err != nil {
			logx.WithContext(ctx).Errorf("UpdateVendor: invalidate cache failed: %v", err)
		}
	}
	return w
}

// Create adds a vendor.
func CreateHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.VendorReq) (any, error) {
		p, err := bowide.ToParams(req.Param)
		if err != nil {
			return nil, err
		}
		return nil, svcOf(s).Create(ctx, p)
	})
}

// Update changes the non-zero fields of a vendor.
func UpdateHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.VendorReq) (any, error) {
		p, err := bowide.ToParams(req.Param)
		if err != nil {
			return nil, err
		}
		return nil, svcOf(s).Update(ctx, p)
	})
}

// Delete removes vendors by id (a single id and/or a batch).
func DeleteHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.BoDeleteReq) (any, error) {
		ids := append([]int64{}, req.Param.Ids...)
		if req.Param.Id > 0 {
			ids = append(ids, req.Param.Id)
		}
		return nil, svcOf(s).Delete(ctx, ids)
	})
}

// List pages through the vendors.
func ListHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.ListHandler(func(ctx context.Context, req *types.BoListReq) (*bo.Listing, error) {
		return svcOf(s).List(ctx, req.Condition.PageIndex, req.Condition.PageSize)
	})
}
