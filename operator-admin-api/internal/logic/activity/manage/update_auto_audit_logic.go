// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateAutoAuditLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewUpdateAutoAuditLogic 修改活动自动审核配置
func NewUpdateAutoAuditLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateAutoAuditLogic {
	return &UpdateAutoAuditLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateAutoAuditLogic) UpdateAutoAudit(req *types.UpdateAutoAuditReq) (resp *types.UpdateAutoAuditResp, err error) {
	rpcResp, err := l.svcCtx.ActivityRpc.UpdateAutoAudit(l.ctx, &activitypb.UpdateAutoAuditReq{
		Id:              req.Id,
		AutoAudit:       req.AutoAudit,
		AutoAuditMaxAmt: req.AutoAuditMaxAmt,
	})
	if err != nil {
		return nil, err
	}
	return &types.UpdateAutoAuditResp{Id: rpcResp.GetId()}, nil
}
