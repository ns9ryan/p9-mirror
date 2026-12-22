package activityservicelogic

import (
	"context"
	"errors"
	"oa.98ent.com/p9/common/audit"

	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository/admin"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
)

type UpdateAutoAuditLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateAutoAuditLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateAutoAuditLogic {
	return &UpdateAutoAuditLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// UpdateAutoAudit 修改活动自动审核配置
func (l *UpdateAutoAuditLogic) UpdateAutoAudit(in *activitypb.UpdateAutoAuditReq) (resp *activitypb.UpdateAutoAuditResp, err error) {
	var snapshots audit.Snapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "activity.auto-audit.update", &err, func(result error) audit.Operation {
		return snapshots.Operation(audit.TargetActivity, result)
	})()

	var capture *audit.Snapshots
	if l.svcCtx.LogCenterRpc != nil {
		capture = &snapshots
	}

	if _, ok := ctxdata.OperatorClaimsFromCtx(l.ctx); !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}
	if in.GetId() <= 0 {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidID))
	}
	if in.GetAutoAuditMaxAmt() < 0 {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}

	adminServ := admin.NewService(l.svcCtx.DB)
	if err := adminServ.UpdateAutoAudit(
		l.ctx,
		in.GetId(),
		in.GetAutoAudit(),
		in.GetAutoAuditMaxAmt(),
		capture,
	); err != nil {
		switch {
		case errors.Is(err, admin.ErrActivityClosed):
			return nil, xerr.RpcErr(xerr.BadRequest(i18n.ActivityClosed))
		case errors.Is(err, admin.ErrInvalidAutoAuditMaxAmt):
			return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
		case ent.IsNotFound(err):
			return nil, xerr.RpcErr(xerr.EntNotFound(i18n.NotFound, err))
		case ent.IsConstraintError(err):
			return nil, xerr.RpcErr(xerr.EntConstraintError(i18n.InvalidParam, err))
		case ent.IsValidationError(err):
			return nil, xerr.RpcErr(xerr.EntValidationError(i18n.InvalidParam, err))
		default:
			return nil, xerr.RpcErr(err)
		}
	}

	return &activitypb.UpdateAutoAuditResp{Id: in.GetId()}, nil
}
