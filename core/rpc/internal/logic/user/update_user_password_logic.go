package user

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateUserPasswordLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateUserPasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateUserPasswordLogic {
	return &UpdateUserPasswordLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateUserPasswordLogic) UpdateUserPassword(in *core.PasswordReq) (_ *core.Empty, err error) {
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "user.password.reset", &err, func(businessErr error) audit.Operation {
		return userAuditTarget(l.ctx, l.svcCtx.Deps, in.GetUserId(), businessErr)
	})()
	if err := l.svcCtx.Deps.ChangePassword(l.ctx, ctxdata.ClaimsFromCtx(l.ctx), in.UserId, in.Password); err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &core.Empty{}, nil
}
