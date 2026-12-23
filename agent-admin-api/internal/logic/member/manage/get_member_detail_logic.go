// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetMemberDetailLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 会员详情
func NewGetMemberDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMemberDetailLogic {
	return &GetMemberDetailLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetMemberDetailLogic) GetMemberDetail(req *types.GetMemberDetailReq) (resp *types.MemberDetailResp, err error) {
	if req == nil {
		req = &types.GetMemberDetailReq{}
	}
	rpcResp, err := l.svcCtx.MemberRpc.GetDetail(l.ctx, &memberpb.GetMemberDetailRequest{
		MemberId: req.Id,
	})
	if err != nil {
		return nil, err
	}
	return &types.MemberDetailResp{
		Id:                 rpcResp.GetId(),
		Code:               rpcResp.GetCode(),
		Account:            rpcResp.GetAccount(),
		Nickname:           rpcResp.GetNickname(),
		AgentId:            rpcResp.GetAgentId(),
		AgentAccount:       rpcResp.GetAgentAccount(),
		AgentLineCode:      rpcResp.GetAgentLineCode(),
		Status:             rpcResp.GetStatus(),
		ChatDisabled:       rpcResp.GetChatDisabled(),
		BettingDisabled:    rpcResp.GetBettingDisabled(),
		WithdrawalDisabled: rpcResp.GetWithdrawalDisabled(),
		RegisterMethod:     rpcResp.GetRegisterMethod(),
		RegisterChannel:    rpcResp.GetRegisterChannel(),
		CreatedAt:          rpcResp.GetCreatedAt(),
		RegisterIp:         rpcResp.GetRegisterIp(),
		RegisterDeviceCode: rpcResp.GetRegisterDeviceCode(),
		RegisterDomain:     rpcResp.GetRegisterDomain(),
		LastLoginAt:        rpcResp.GetLastLoginAt(),
		LastLoginIp:        rpcResp.GetLastLoginIp(),
		InviterMemberId:    rpcResp.GetInviterMemberId(),
		Remark:             rpcResp.GetRemark(),
		Gender:             rpcResp.GetGender(),
		Birthday:           rpcResp.GetBirthday(),
		RegionCode:         rpcResp.GetRegionCode(),
	}, nil
}
