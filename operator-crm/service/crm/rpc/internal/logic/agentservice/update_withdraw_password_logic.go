package agentservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateWithdrawPasswordLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateWithdrawPasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateWithdrawPasswordLogic {
	return &UpdateWithdrawPasswordLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateWithdrawPasswordLogic) UpdateWithdrawPassword(in *agentpb.UpdateWithdrawPasswordReq) (_ *agentpb.Empty, err error) {
	var operation audit.Operation
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "agent.withdraw-password.reset", &err, func(error) audit.Operation {
		return operation
	})()
	resp, err := l.svcCtx.Agent.UpdateWithdrawPasswordWithAudit(l.ctx, in, &operation)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
