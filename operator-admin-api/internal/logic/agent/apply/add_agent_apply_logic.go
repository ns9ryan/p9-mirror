// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package apply

import (
	"context"

	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type AddAgentApplyLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 申请代理添加
func NewAddAgentApplyLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AddAgentApplyLogic {
	return &AddAgentApplyLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *AddAgentApplyLogic) AddAgentApply(req *types.AddAgentApplyReq) (resp *types.AgentApplyItem, err error) {
	// 调用 RPC 添加代理申请
	rpcResp, err := l.svcCtx.AgentRpc.AddAgentApply(l.ctx, &agentpb.AddAgentApplyReq{
		Account:        req.Account,
		Realname:       req.Realname,
		Mobile:         req.Mobile,
		RegisterSource: 3, // 3 表示管理员添加
		ApplyShareRate: req.ApplyShareRate,
		MemberCode:     req.MemberCode,
		ApplyRemark:    req.ApplyRemark,
	})
	if err != nil {
		return nil, err
	}

	// 转换返回结果
	resp = &types.AgentApplyItem{
		Id:             rpcResp.Id,
		Account:        rpcResp.Account,
		Realname:       rpcResp.Realname,
		Mobile:         rpcResp.Mobile,
		RegisterSource: rpcResp.RegisterSource,
		ApplyShareRate: rpcResp.ApplyShareRate,
		MemberAccount:  rpcResp.MemberAccount,
		MemberCode:     rpcResp.MemberCode,
		AuditStatus:    rpcResp.AuditStatus,
		RejectReason:   rpcResp.RejectReason,
		ApplyRemark:    rpcResp.ApplyRemark,
		RegisterAt:     rpcResp.RegisterAt,
		AuditedAt:      rpcResp.AuditedAt,
		Auditor:        rpcResp.Auditor,
		AgentId:        rpcResp.AgentId,
	}

	return resp, nil
}
