package agentservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/audit"

	"oa.98ent.com/p9/common/xerr"
	agentdao "oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao/agent"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateAgentStatusLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateAgentStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateAgentStatusLogic {
	return &UpdateAgentStatusLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// UpdateAgentStatus 更新代理账号状态：1正常 2冻结 3禁用。
func (l *UpdateAgentStatusLogic) UpdateAgentStatus(in *agentpb.UpdateAgentStatusReq) (_ *agentpb.Empty, err error) {
	snapshots := agentdao.AuditSnapshots{}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "agent.status.update", &err, func(err error) audit.Operation {
		return snapshots.Operation(audit.TargetAgent, err)
	})()
	ctx := agentdao.WithAuditSnapshots(l.ctx, &snapshots)
	resp, err := l.svcCtx.Agent.UpdateStatus(ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
