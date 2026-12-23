// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	agentconv "oa.98ent.com/p9/agent-admin-api/internal/logic/agent"
	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetAgentDetailLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 代理详情
func NewGetAgentDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetAgentDetailLogic {
	return &GetAgentDetailLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetAgentDetailLogic) GetAgentDetail(req *types.GetAgentDetailReq) (resp *types.AgentProfile, err error) {
	if req == nil {
		req = &types.GetAgentDetailReq{}
	}
	rpcResp, err := l.svcCtx.AgentRpc.GetAgentProfile(l.ctx, &agentpb.GetAgentProfileReq{
		AgentId: req.Id,
	})
	if err != nil {
		return nil, err
	}
	return agentconv.AgentProfileFromPB(rpcResp), nil
}
