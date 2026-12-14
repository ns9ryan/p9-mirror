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

type UpdateAgentProfileLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateAgentProfileLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateAgentProfileLogic {
	return &UpdateAgentProfileLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UpdateAgentProfileLogic) UpdateAgentProfile(in *agentpb.UpdateAgentProfileReq) (_ *agentpb.AgentProfile, err error) {
	snapshots := agentdao.AuditSnapshots{}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "agent.profile.update", &err, func(err error) audit.Operation {
		return snapshots.Operation(audit.TargetAgent, err)
	})()
	ctx := agentdao.WithAuditSnapshots(l.ctx, &snapshots)
	resp, err := l.svcCtx.Agent.UpdateProfile(ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
