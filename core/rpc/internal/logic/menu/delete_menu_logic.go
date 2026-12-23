package menu

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/utils"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/model"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type DeleteMenuLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteMenuLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteMenuLogic {
	return &DeleteMenuLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *DeleteMenuLogic) DeleteMenu(in *core.IDsReq) (_ *core.Empty, err error) {
	ids := utils.ResolveIDs(in.GetId(), in.GetIds())
	var deleted *model.Menu
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "menu.delete", &err, func(businessErr error) audit.Operation {
		if len(ids) == 1 {
			operation := audit.Resource(audit.TargetMenu, ids[0])
			if deleted != nil {
				operation.Before = map[string]any{"title": deleted.Title, "name": deleted.Name}
			}
			return operation
		}
		if businessErr == nil && len(ids) > 1 {
			return audit.Operation{After: map[string]any{"affectedCount": len(ids)}}
		}
		return audit.Operation{}
	})()
	deleted, err = l.svcCtx.Deps.DeleteMenusWithSnapshot(l.ctx, ids)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
