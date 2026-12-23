package i18n

import (
	"context"
	"strconv"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/service"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateI18nLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateI18nLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateI18nLogic {
	return &UpdateI18nLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateI18nLogic) UpdateI18N(in *core.UpdateI18NReq) (_ *core.Empty, err error) {
	snapshots := audit.Snapshots{TargetID: strconv.FormatInt(in.GetId(), 10)}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "i18n.update", &err, func(businessErr error) audit.Operation {
		return snapshots.Operation("i18n_entry", businessErr)
	})()
	err = l.svcCtx.Deps.UpdateI18nWithAudit(l.ctx, service.UpdateI18nReq{
		ID: in.Id, I18nCode: in.I18NCode, I18nGroup: in.I18NGroup, TransKey: in.TransKey, Lang: in.Lang, Value: in.Value,
	}, &snapshots)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
