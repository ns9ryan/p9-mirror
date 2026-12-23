package role

import (
	"context"
	"strconv"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/logic"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/service"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateRoleLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateRoleLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateRoleLogic {
	return &UpdateRoleLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateRoleLogic) UpdateRole(in *core.UpdateRoleReq) (_ *core.Empty, err error) {
	snapshots := audit.Snapshots{TargetID: strconv.FormatInt(in.GetId(), 10)}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "role.update", &err, func(businessErr error) audit.Operation {
		return snapshots.Operation(audit.TargetRole, businessErr)
	})()
	err = l.svcCtx.Deps.UpdateRoleWithAudit(l.ctx, ctxdata.ClaimsFromCtx(l.ctx), service.UpdateRoleReq{
		ID: in.Id, RoleName: in.RoleName, Description: in.Description, Status: logic.ToInt16Ptr(in.Status), SortNo: logic.ToIntPtr(in.SortNo),
	}, &snapshots)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
