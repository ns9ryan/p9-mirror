package bovendorconfig

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/ent/vendordb"
)

type UpdateLogic struct{ base }

func NewUpdateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateLogic {
	return &UpdateLogic{newBase(ctx, svcCtx)}
}

// Update replaces code, settings and notes of a config found by id (preferred) or code.
// Whatever is sent replaces the stored value, so notes can be cleared and settings set to {}.
// Renaming a code must not collide with another config, and both the old and new code are
// cleared from the cache.
func (l *UpdateLogic) Update(req *types.VendorConfigReq) (any, error) {
	p := req.Param
	store := l.svcCtx.VendorConfigs

	var old *vendordb.VendorConfig
	var err error
	switch {
	case p.Id != 0:
		old, err = store.FindOne(l.ctx, p.Id)
	case p.Code != "":
		old, err = store.FindOneByCode(l.ctx, p.Code)
	default:
		return nil, fmt.Errorf("id or code params invalid")
	}
	if isNotFound(err) {
		return nil, fmt.Errorf("vendor config not found")
	}
	if err != nil {
		return nil, fmt.Errorf("UpdateVendorConfig|%v", err)
	}

	newCode := p.Code
	if newCode == "" {
		newCode = old.Code
	}
	if newCode != old.Code { // code has a unique index
		switch other, err := store.FindOneByCode(l.ctx, newCode); {
		case err == nil && other.ID != old.ID:
			return nil, fmt.Errorf("vendor config code existed: %s", newCode)
		case err != nil && !isNotFound(err):
			return nil, fmt.Errorf("UpdateVendorConfig|%v", err)
		}
	}
	settings, err := settingsJSON(p.Settings)
	if err != nil {
		return nil, err
	}

	upd := *old
	upd.Code, upd.Settings, upd.Notes = newCode, settings, p.Notes // update_at is stamped by the schema
	if err := store.Update(l.ctx, &upd); err != nil {
		l.Errorf("UpdateVendorConfig|%v", err)
		return nil, fmt.Errorf("UpdateVendorConfig|%v", err)
	}
	return nil, l.invalidate(old.Code, newCode)
}
