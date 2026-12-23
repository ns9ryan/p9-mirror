// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package profile

import (
	"context"

	agentconv "oa.98ent.com/p9/agent-admin-api/internal/logic/agent"
	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetSelfProfileLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 获取本人资料
func NewGetSelfProfileLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetSelfProfileLogic {
	return &GetSelfProfileLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetSelfProfileLogic) GetSelfProfile() (resp *types.AgentProfile, err error) {
	agentId := ctxdata.UserIDFromCtx(l.ctx)
	rpcResp, err := l.svcCtx.AgentRpc.GetAgentProfile(l.ctx, &agentpb.GetAgentProfileReq{
		AgentId: agentId,
	})
	if err != nil {
		return nil, err
	}
	return agentconv.AgentProfileFromPB(rpcResp), nil
}
