package user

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

type BindUserRolesLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBindUserRolesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BindUserRolesLogic {
	return &BindUserRolesLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *BindUserRolesLogic) BindUserRoles(in *core.BindRolesReq) (_ *core.Empty, err error) {
	snapshots := audit.Snapshots{TargetID: strconv.FormatInt(in.GetUserId(), 10)}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "user.roles.update", &err, func(businessErr error) audit.Operation {
		return snapshots.Operation(audit.TargetAdminUser, businessErr)
	})()
	err = l.svcCtx.Deps.BindUserRolesWithAudit(l.ctx, ctxdata.ClaimsFromCtx(l.ctx), service.BindRolesReq{UserID: in.UserId, RoleIDs: in.RoleIds}, &snapshots)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
