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

type CheckAgentAccountLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 检查代理账号是否已存在
func NewCheckAgentAccountLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CheckAgentAccountLogic {
	return &CheckAgentAccountLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CheckAgentAccountLogic) CheckAgentAccount(req *types.CheckAgentAccountReq) (resp *types.CheckAgentAccountResp, err error) {
	if req == nil {
		req = &types.CheckAgentAccountReq{}
	}
	rpcResp, err := l.svcCtx.AgentRpc.CheckAgentAccount(l.ctx, &agentpb.CheckAgentAccountReq{
		Account: req.Account,
	})
	if err != nil {
		return nil, err
	}
	return &types.CheckAgentAccountResp{
		Exists: rpcResp.GetExists(),
	}, nil
}
