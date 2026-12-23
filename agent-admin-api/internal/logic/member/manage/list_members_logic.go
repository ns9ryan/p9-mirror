// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListMembersLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 会员列表
func NewListMembersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMembersLogic {
	return &ListMembersLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListMembersLogic) ListMembers(req *types.ListMembersReq) (resp *types.ListMembersResp, err error) {
	if req == nil {
		req = &types.ListMembersReq{}
	}
	agentId := ctxdata.UserIDFromCtx(l.ctx)
	pbReq := &memberpb.ListMembersRequest{
		Page:            int64(req.Page),
		PageSize:        int64(req.PageSize),
		Keyword:         req.Keyword,
		TimeType:        memberpb.MemberTimeType(req.TimeType),
		BettingDisabled: req.BettingDisabled,
		NoPhone:         req.NoPhone,
		NoEmail:         req.NoEmail,
		Deposited:       req.Deposited,
		NotDeposited:    req.NotDeposited,
		AgentId:         &agentId,
	}
	if req.TimeStart > 0 {
		pbReq.StartAt = &req.TimeStart
	}
	if req.TimeEnd > 0 {
		pbReq.EndAt = &req.TimeEnd
	}
	if req.Status > 0 {
		pbReq.Status = &req.Status
	}
	rpcResp, err := l.svcCtx.MemberRpc.List(l.ctx, pbReq)
	if err != nil {
		return nil, err
	}
	list := make([]types.MemberListItem, 0, len(rpcResp.GetList()))
	for _, m := range rpcResp.GetList() {
		if m == nil {
			continue
		}
		item := types.MemberListItem{
			Id:                 m.Id,
			Code:               m.Code,
			Account:            m.Account,
			Nickname:           m.Nickname,
			AgentId:            m.AgentId,
			AgentAccount:       m.AgentAccount,
			Status:             m.Status,
			ChatDisabled:       m.ChatDisabled,
			BettingDisabled:    m.BettingDisabled,
			WithdrawalDisabled: m.WithdrawalDisabled,
			RegisterMethod:     m.RegisterMethod,
			RegisterChannel:    m.RegisterChannel,
			CreatedAt:          m.CreatedAt,
			LastLoginAt:        m.GetLastLoginAt(),
			LastLoginIp:        m.GetLastLoginIp(),
			Phone:              m.GetPhone(),
			Email:              m.GetEmail(),
			Remark:             m.GetRemark(),
		}
		list = append(list, item)
	}
	return &types.ListMembersResp{List: list, Total: rpcResp.GetTotal()}, nil
}
