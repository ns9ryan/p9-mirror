package i18n

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/utils"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type DeleteI18nLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteI18nLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteI18nLogic {
	return &DeleteI18nLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *DeleteI18nLogic) DeleteI18N(in *core.IDsReq) (_ *core.Empty, err error) {
	ids := utils.ResolveIDs(in.GetId(), in.GetIds())
	var deletedName string
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "i18n.delete", &err, func(error) audit.Operation {
		if len(ids) == 1 {
			operation := audit.Resource("i18n_entry", ids[0])
			if deletedName != "" {
				operation.Before = map[string]any{"transKey": deletedName}
			}
			return operation
		}
		return audit.Operation{}
	})()
	deletedName, err = l.svcCtx.Deps.DeleteI18nsWithName(l.ctx, ids)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
