package bovendorconfig

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/bo"
)

type ListLogic struct{ base }

func NewListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListLogic {
	return &ListLogic{newBase(ctx, svcCtx)}
}

// List returns one page of configs, newest first.
func (l *ListLogic) List(req *types.BoListReq) (*bo.Listing, error) {
	page, limit, offset := bo.Page(req.Condition.PageIndex, req.Condition.PageSize)
	rows, total, err := l.svcCtx.VendorConfigs.FindPage(l.ctx, limit, offset)
	if err != nil {
		l.Errorf("GetVendorConfigList|%v", err)
		return nil, fmt.Errorf("GetVendorConfigList|%v", err)
	}
	items := make([]*Item, 0, len(rows))
	for _, r := range rows {
		items = append(items, toItem(r))
	}
	return &bo.Listing{List: items, Count: total, Page: page}, nil
}
