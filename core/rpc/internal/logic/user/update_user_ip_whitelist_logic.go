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

type UpdateUserIpWhitelistLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateUserIpWhitelistLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateUserIpWhitelistLogic {
	return &UpdateUserIpWhitelistLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateUserIpWhitelistLogic) UpdateUserIpWhitelist(in *core.UpdateUserIpWhitelistReq) (_ *core.Empty, err error) {
	snapshots := audit.Snapshots{TargetID: strconv.FormatInt(in.GetId(), 10)}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "user.ip-whitelist.update", &err, func(businessErr error) audit.Operation {
		return snapshots.Operation(audit.TargetAdminUser, businessErr)
	})()
	err = l.svcCtx.Deps.UpdateUserIpWhitelistWithAudit(l.ctx, ctxdata.ClaimsFromCtx(l.ctx), service.UpdateUserIpWhitelistReq{
		ID: in.Id, IPWhitelistEnabled: int16(in.IpWhitelistEnabled), IPWhitelist: in.IpWhitelist,
	}, &snapshots)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
