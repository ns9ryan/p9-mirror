// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"
)

type ResetAgentLoginPasswordLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 重置代理登录密码
func NewResetAgentLoginPasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ResetAgentLoginPasswordLogic {
	return &ResetAgentLoginPasswordLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ResetAgentLoginPasswordLogic) ResetAgentLoginPassword(req *types.ResetAgentLoginPasswordReq) (resp *types.ResetAgentLoginPasswordResp, err error) {
	if req == nil {
		req = &types.ResetAgentLoginPasswordReq{}
	}

	operatorId := ctxdata.UserIDFromCtx(l.ctx)

	// 禁止重置自己的密码（通过 profile 接口改）
	if req.AgentId == operatorId {
		return nil, xerr.Forbidden("common.forbidden")
	}

	// 获取目标代理的祖先链：list[0] 是目标本身，之后依次为直接上级直到顶层
	ancestorsResp, err := l.svcCtx.AgentRpc.AncestorsById(l.ctx, &agentpb.AncestorsByIDReq{
		AgentId: req.AgentId,
	})
	if err != nil {
		return nil, err
	}

	// 验证操作者在目标代理的归属链上，且层级更高（level 数值更小）
	var targetLevel int32
	var operatorLevel int32
	operatorInChain := false

	for i, item := range ancestorsResp.GetList() {
		if i == 0 {
			targetLevel = item.GetLevel()
			continue
		}
		if item.GetId() == operatorId {
			operatorLevel = item.GetLevel()
			operatorInChain = true
			break
		}
	}

	if !operatorInChain || operatorLevel >= targetLevel {
		return nil, xerr.Forbidden("common.forbidden")
	}

	rpcResp, err := l.svcCtx.AgentRpc.ResetLoginPassword(l.ctx, &agentpb.ResetLoginPasswordReq{
		AgentId: req.AgentId,
	})
	if err != nil {
		return nil, err
	}
	return &types.ResetAgentLoginPasswordResp{
		Password: rpcResp.GetPassword(),
	}, nil
}
