package bovendorconfig

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/ent/vendordb"
)

type CreateLogic struct{ base }

func NewCreateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateLogic {
	return &CreateLogic{newBase(ctx, svcCtx)}
}

// Create adds a config. The code must be new (it is the lookup key vendors use).
func (l *CreateLogic) Create(req *types.VendorConfigReq) (any, error) {
	p := req.Param
	if p.Code == "" {
		return nil, fmt.Errorf("CreateVendorConfig param invalid: code is required")
	}
	switch _, err := l.svcCtx.VendorConfigs.FindOneByCode(l.ctx, p.Code); {
	case err == nil:
		return nil, fmt.Errorf("vendor config code existed: %s", p.Code)
	case !isNotFound(err):
		return nil, fmt.Errorf("CreateVendorConfig|%v", err)
	}
	settings, err := settingsJSON(p.Settings)
	if err != nil {
		return nil, err
	}
	if err := l.svcCtx.VendorConfigs.Insert(l.ctx, &vendordb.VendorConfig{Code: p.Code, Settings: settings, Notes: p.Notes}); err != nil {
		l.Errorf("CreateVendorConfig|%v", err)
		return nil, fmt.Errorf("CreateVendorConfig|%v", err)
	}
	return nil, l.invalidate(p.Code)
}
