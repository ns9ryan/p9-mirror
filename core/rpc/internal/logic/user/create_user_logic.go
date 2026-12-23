package user

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/logic"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/service"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateUserLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCreateUserLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateUserLogic {
	return &CreateUserLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *CreateUserLogic) CreateUser(in *core.CreateUserReq) (result *core.UserPublic, err error) {
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "user.create", &err, func(businessErr error) audit.Operation {
		operation := audit.Resource(audit.TargetAdminUser, result.GetId())
		if businessErr == nil {
			operation.After = map[string]any{"username": result.GetUsername()}
		}
		return operation
	})()
	u, err := l.svcCtx.Deps.CreateUser(l.ctx, ctxdata.ClaimsFromCtx(l.ctx), service.CreateUserReq{
		Username: in.Username, Password: in.Password, DisplayName: in.DisplayName,
		Mobile: in.Mobile, Email: in.Email, Status: int16(in.Status), RoleIDs: in.RoleIds,
	})
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	roles, err := l.svcCtx.Deps.RolesOfUser(l.ctx, u.ID)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return logic.ToUserPublic(service.PublicUser(u, roles)), nil
}
