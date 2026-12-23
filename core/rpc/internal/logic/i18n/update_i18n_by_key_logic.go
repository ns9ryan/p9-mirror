package i18n

import (
	"context"
	"strings"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/service"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateI18nByKeyLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateI18nByKeyLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateI18nByKeyLogic {
	return &UpdateI18nByKeyLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateI18nByKeyLogic) UpdateI18NByKey(in *core.UpdateI18NByKeyReq) (_ *core.Empty, err error) {
	snapshots := audit.Snapshots{TargetID: strings.TrimSpace(in.GetTransKey())}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "i18n.update-by-key", &err, func(businessErr error) audit.Operation {
		return snapshots.Operation("i18n_entry", businessErr)
	})()
	err = l.svcCtx.Deps.UpdateI18nByKeyWithAudit(l.ctx, service.UpdateI18nByKeyReq{
		I18nCode: in.GetI18NCode(), I18nGroup: in.GetI18NGroup(), TransKey: in.GetTransKey(), Data: in.GetData(),
	}, &snapshots)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
