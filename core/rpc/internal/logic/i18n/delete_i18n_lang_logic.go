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

type DeleteI18nLangLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteI18nLangLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteI18nLangLogic {
	return &DeleteI18nLangLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *DeleteI18nLangLogic) DeleteI18NLang(in *core.IDsReq) (_ *core.Empty, err error) {
	ids := utils.ResolveIDs(in.GetId(), in.GetIds())
	var deletedName string
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "i18n.lang.delete", &err, func(error) audit.Operation {
		if len(ids) == 1 {
			operation := audit.Resource("i18n_lang", ids[0])
			if deletedName != "" {
				operation.Before = map[string]any{"name": deletedName}
			}
			return operation
		}
		return audit.Operation{}
	})()
	deletedName, err = l.svcCtx.Deps.DeleteI18nLangsWithName(l.ctx, ids)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
