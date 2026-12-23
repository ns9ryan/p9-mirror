package bovendorconfig

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
)

type DeleteLogic struct{ base }

func NewDeleteLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteLogic {
	return &DeleteLogic{newBase(ctx, svcCtx)}
}

// Delete removes configs by id: the single id and the batch are merged, duplicates are skipped,
// and one failing id does not stop the others. A deleted config is hard-deleted, so the vendor has
// no credentials any more (v2 has no static fallback).
func (l *DeleteLogic) Delete(req *types.BoDeleteReq) (any, error) {
	ids := append([]int64{}, req.Param.Ids...)
	if req.Param.Id > 0 {
		ids = append(ids, req.Param.Id)
	}
	if len(ids) == 0 {
		l.Errorf("DeleteVendorConfig param invalid")
		return nil, fmt.Errorf("DeleteVendorConfig param invalid")
	}

	var msgs []string
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if err := l.deleteOne(id); err != nil {
			msgs = append(msgs, fmt.Sprintf("%d: %v", id, err))
		}
	}
	if len(msgs) > 0 {
		return nil, failed("DeleteVendorConfig", msgs)
	}
	return nil, nil
}

func (l *DeleteLogic) deleteOne(id int64) error {
	if id < 1 {
		return fmt.Errorf("param invalid")
	}
	row, err := l.svcCtx.VendorConfigs.FindOne(l.ctx, id)
	if isNotFound(err) {
		return fmt.Errorf("vendor config not found")
	}
	if err != nil {
		return fmt.Errorf("DeleteVendorConfig|%v", err)
	}
	if err := l.svcCtx.VendorConfigs.Delete(l.ctx, id); err != nil {
		l.Errorf("DeleteVendorConfig|%v", err)
		return fmt.Errorf("DeleteVendorConfig|%v", err)
	}
	return l.invalidate(row.Code)
}
