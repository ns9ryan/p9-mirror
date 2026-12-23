package i18n

import (
	"context"
	"strconv"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type ReorderI18nLangLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewReorderI18nLangLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReorderI18nLangLogic {
	return &ReorderI18nLangLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ReorderI18nLangLogic) ReorderI18NLang(in *core.ReorderI18NLangReq) (_ *core.Empty, err error) {
	snapshots := audit.Snapshots{TargetID: strconv.FormatInt(in.GetId(), 10)}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "i18n.lang.reorder", &err, func(businessErr error) audit.Operation {
		return snapshots.Operation("i18n_lang", businessErr)
	})()
	if err := l.svcCtx.Deps.ReorderI18nLangWithAudit(l.ctx, in.GetId(), in.GetTargetId(), &snapshots); err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
