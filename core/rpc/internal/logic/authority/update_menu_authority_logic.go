package authority

import (
	"context"
	"strconv"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/service"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateMenuAuthorityLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateMenuAuthorityLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateMenuAuthorityLogic {
	return &UpdateMenuAuthorityLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateMenuAuthorityLogic) UpdateMenuAuthority(in *core.MenuAuthReq) (_ *core.Empty, err error) {
	snapshots := audit.Snapshots{TargetID: strconv.FormatInt(in.GetRoleId(), 10)}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "authority.menu.update", &err, func(businessErr error) audit.Operation {
		return snapshots.Operation(audit.TargetRole, businessErr)
	})()
	err = l.svcCtx.Deps.UpdateMenuAuthorityWithAudit(l.ctx, ctxdata.ClaimsFromCtx(l.ctx), service.MenuAuthReq{RoleID: in.RoleId, MenuIDs: in.MenuIds}, &snapshots)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
