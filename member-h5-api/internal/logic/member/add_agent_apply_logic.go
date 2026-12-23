package member

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"oa.98ent.com/p9/member-h5-api/internal/svc"
	"oa.98ent.com/p9/member-h5-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"
)

// AddAgentApplyLogic 处理会员代理申请请求。
type AddAgentApplyLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewAddAgentApplyLogic 构造当前请求的代理申请逻辑。
func NewAddAgentApplyLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AddAgentApplyLogic {
	return &AddAgentApplyLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

// AddAgentApply 验证代理申请参数并调用 RPC 服务。
func (l *AddAgentApplyLogic) AddAgentApply(req *types.AddAgentApplyRequest) (*types.AddAgentApplyResponse, error) {
	l.Infof("[AddAgentApply] 🟢 步骤1：会员代理申请请求")

	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	// 参数验证
	if req.Account = strings.TrimSpace(req.Account); req.Account == "" {
		return nil, status.Error(codes.InvalidArgument, "account is required")
	}

	if req.Realname = strings.TrimSpace(req.Realname); req.Realname == "" {
		return nil, status.Error(codes.InvalidArgument, "realname is required")
	}

	if req.Mobile = strings.TrimSpace(req.Mobile); req.Mobile == "" {
		return nil, status.Error(codes.InvalidArgument, "mobile is required")
	}

	if req.MemberCode = strings.TrimSpace(req.MemberCode); req.MemberCode == "" {
		return nil, status.Error(codes.InvalidArgument, "member_code is required")
	}

	if req.RegisterSource < 1 || req.RegisterSource > 4 {
		return nil, status.Error(codes.InvalidArgument, "invalid register_source, must be 1-4")
	}

	if req.ApplyShareRate < 0 || req.ApplyShareRate > 100 {
		return nil, status.Error(codes.InvalidArgument, "invalid apply_share_rate, must be 0-100")
	}

	l.Infof("[AddAgentApply] 🟢 步骤2：参数验证完成，准备调用 RPC")
	l.Infof("[AddAgentApply] 参数信息: account=%s, realname=%s, mobile=%s, memberCode=%s, shareRate=%d",
		req.Account, req.Realname, req.Mobile, req.MemberCode, req.ApplyShareRate)

	// 调用 RPC 服务
	rpcReq := &agentpb.AddAgentApplyReq{
		Account:        req.Account,
		Realname:       req.Realname,
		Mobile:         req.Mobile,
		RegisterSource: req.RegisterSource,
		ApplyShareRate: req.ApplyShareRate,
		MemberCode:     req.MemberCode,
		ApplyRemark:    strings.TrimSpace(req.ApplyRemark),
	}

	l.Infof("[AddAgentApply] 🟢 步骤3：调用 RPC AgentService.AddAgentApply")
	rpcResp, err := l.svcCtx.OperatorAgentRpc.AddAgentApply(l.ctx, rpcReq)
	if err != nil {
		l.Errorf("[AddAgentApply] ❌ RPC 调用失败: %v", err)
		return nil, err
	}

	l.Infof("[AddAgentApply] 🟢 步骤4：RPC 调用成功，返回结果")

	// 转换响应
	resp := &types.AddAgentApplyResponse{
		Id:             rpcResp.Id,
		Account:        rpcResp.Account,
		Realname:       rpcResp.Realname,
		Mobile:         rpcResp.Mobile,
		RegisterSource: rpcResp.RegisterSource,
		ApplyShareRate: rpcResp.ApplyShareRate,
		MemberAccount:  rpcResp.MemberAccount,
		MemberCode:     rpcResp.MemberCode,
		MemberId:       rpcResp.MemberId,
		AuditStatus:    rpcResp.AuditStatus,
		RegisterAt:     rpcResp.RegisterAt,
		ApplyRemark:    rpcResp.ApplyRemark,
	}

	l.Infof("[AddAgentApply] 🟢 代理申请已提交: id=%d, account=%s, status=%d", resp.Id, resp.Account, resp.AuditStatus)

	return resp, nil
}
