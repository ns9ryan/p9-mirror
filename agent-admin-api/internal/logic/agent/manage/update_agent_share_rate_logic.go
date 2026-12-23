// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateAgentShareRateLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 修改代理占成
func NewUpdateAgentShareRateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateAgentShareRateLogic {
	return &UpdateAgentShareRateLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateAgentShareRateLogic) UpdateAgentShareRate(req *types.UpdateAgentShareRateReq) (resp *types.BaseMsgResp, err error) {
	if req == nil {
		req = &types.UpdateAgentShareRateReq{}
	}
	_, err = l.svcCtx.AgentRpc.UpdateAgentShareRate(l.ctx, &agentpb.UpdateAgentShareRateReq{
		AgentId:   req.AgentId,
		ShareRate: req.ShareRate,
	})
	if err != nil {
		return nil, err
	}
	return &types.BaseMsgResp{Result: "ok"}, nil
}
