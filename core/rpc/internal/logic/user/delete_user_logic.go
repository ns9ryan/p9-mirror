package user

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/utils"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type DeleteUserLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteUserLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteUserLogic {
	return &DeleteUserLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *DeleteUserLogic) DeleteUser(in *core.IDsReq) (_ *core.Empty, err error) {
	ids := utils.ResolveIDs(in.GetId(), in.GetIds())
	var deletedName string
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "user.delete", &err, func(error) audit.Operation {
		if len(ids) == 1 {
			operation := audit.Resource(audit.TargetAdminUser, ids[0])
			if deletedName != "" {
				operation.Before = map[string]any{"username": deletedName}
			}
			return operation
		}
		return audit.Operation{}
	})()
	deletedName, err = l.svcCtx.Deps.DeleteUsersWithName(l.ctx, ctxdata.ClaimsFromCtx(l.ctx), ids)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
