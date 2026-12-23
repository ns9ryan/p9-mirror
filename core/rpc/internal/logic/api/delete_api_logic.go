package api

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/utils"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type DeleteApiLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteApiLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteApiLogic {
	return &DeleteApiLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *DeleteApiLogic) DeleteApi(in *core.IDsReq) (_ *core.Empty, err error) {
	ids := utils.ResolveIDs(in.GetId(), in.GetIds())
	var deletedName string
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "api.delete", &err, func(error) audit.Operation {
		if len(ids) == 1 {
			operation := audit.Resource(audit.TargetAPI, ids[0])
			if deletedName != "" {
				operation.Before = map[string]any{"endpoint": deletedName}
			}
			return operation
		}
		return audit.Operation{}
	})()
	deletedName, err = l.svcCtx.Deps.DeleteAPIsWithName(l.ctx, ids)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
