package agentservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CheckAgentAccountLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCheckAgentAccountLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CheckAgentAccountLogic {
	return &CheckAgentAccountLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: agent 检查代理账号是否已存在
func (l *CheckAgentAccountLogic) CheckAgentAccount(in *agentpb.CheckAgentAccountReq) (*agentpb.CheckAgentAccountResp, error) {
	exists, err := l.svcCtx.Agent.CheckAgentExistByAccount(l.ctx, in.GetAccount())
	if err != nil {
		return nil, err
	}
	return &agentpb.CheckAgentAccountResp{Exists: exists}, nil
}
