package bovendordevice

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/logic/bovendormap"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
)

func svcOf(s *svc.ServiceContext) *bovendormap.Service {
	return bovendormap.New(bovendormap.Device, s.VendorDB)
}

func items(in []types.VendorDeviceItem) []bovendormap.Item {
	out := make([]bovendormap.Item, 0, len(in))
	for _, i := range in {
		out = append(out, toItem(i))
	}
	return out
}

func toItem(i types.VendorDeviceItem) bovendormap.Item {
	return bovendormap.Item{Id: i.Id, VenCode: i.VenCode, Ven: i.VenDevice, ID: i.DeviceId}
}

// Create adds device mappings.
func CreateHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.VendorDeviceCreateReq) (any, error) {
		return nil, svcOf(s).Create(ctx, items(req.Param))
	})
}

// Update changes the given fields of one mapping.
func UpdateHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.VendorDeviceUpdateReq) (any, error) {
		return nil, svcOf(s).Update(ctx, toItem(req.Param))
	})
}

// Delete removes mappings by id (a single id and/or a batch).
func DeleteHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.Handler(func(ctx context.Context, req *types.BoDeleteReq) (any, error) {
		ids := append([]int64{}, req.Param.Ids...)
		if req.Param.Id > 0 {
			ids = append(ids, req.Param.Id)
		}
		return nil, svcOf(s).Delete(ctx, ids)
	})
}

// List pages through the mappings.
func ListHandler(s *svc.ServiceContext) http.HandlerFunc {
	return bo.ListHandler(func(ctx context.Context, req *types.BoListReq) (*bo.Listing, error) {
		return svcOf(s).List(ctx, req.Condition.PageIndex, req.Condition.PageSize)
	})
}
