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

type DeleteAgentLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteAgentLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteAgentLogic {
	return &DeleteAgentLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// DeleteAgent 软删除代理。
func (l *DeleteAgentLogic) DeleteAgent(in *agentpb.DeleteAgentReq) (_ *agentpb.Empty, err error) {
	var snapshots agentdao.AuditSnapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "agent.delete", &err, func(err error) audit.Operation {
		return snapshots.Operation(audit.TargetAgent, err)
	})()
	ctx := agentdao.WithAuditSnapshots(l.ctx, &snapshots)
	resp, err := l.svcCtx.Agent.DeleteAgent(ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
