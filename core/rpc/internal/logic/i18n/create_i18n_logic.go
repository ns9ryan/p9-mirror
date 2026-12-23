package i18n

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/logic"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/service"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateI18nLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCreateI18nLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateI18nLogic {
	return &CreateI18nLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *CreateI18nLogic) CreateI18N(in *core.CreateI18NReq) (result *core.I18NInfo, err error) {
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "i18n.create", &err, func(businessErr error) audit.Operation {
		operation := audit.Resource("i18n_entry", result.GetId())
		if businessErr == nil {
			operation.After = map[string]any{"transKey": result.GetTransKey()}
		}
		return operation
	})()
	row, err := l.svcCtx.Deps.CreateI18n(l.ctx, service.CreateI18nReq{
		I18nGroup: in.GetI18NGroup(), TransKey: in.GetTransKey(), Lang: in.GetLang(), Value: in.GetValue(), I18nCode: in.GetI18NCode(),
	})
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return logic.ToI18nInfo(*row), nil
}
