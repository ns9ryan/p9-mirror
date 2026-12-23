// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"
	"oa.98ent.com/p9/agent-admin-api/internal/constants"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListMemberDepositRecordsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 会员存款记录（终态）
func NewListMemberDepositRecordsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMemberDepositRecordsLogic {
	return &ListMemberDepositRecordsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListMemberDepositRecordsLogic) ListMemberDepositRecords(req *types.ListMemberDepositRecordsReq) (resp *types.ListMemberDepositRecordsResp, err error) {
	if req == nil {
		req = &types.ListMemberDepositRecordsReq{}
	}
	// 只允许终态状态：4通过 5拒绝 6支付成功 7支付失败 8支付拒绝，其余自动剔除
	terminalStatuses := []int32{
		constants.DepositOrderStatusApproved,
		constants.DepositOrderStatusRejected,
		constants.DepositOrderStatusPaySuccess,
		constants.DepositOrderStatusPayFailed,
		constants.DepositOrderStatusPayReject,
	}
	allowed := make(map[int32]struct{}, len(terminalStatuses))
	for _, s := range terminalStatuses {
		allowed[s] = struct{}{}
	}
	statuses := make([]int32, 0, len(req.Statuses))
	for _, s := range req.Statuses {
		if _, ok := allowed[s]; ok {
			statuses = append(statuses, s)
		}
	}
	// 未传或全部被剔除时，回落到默认终态集合
	if len(statuses) == 0 {
		statuses = terminalStatuses
	}
	pbReq := &memberdepositorderpb.ListMemberDepositOrdersReq{
		Page:        req.Page,
		PageSize:    req.PageSize,
		MemberId:    req.MemberId,
		DepositType: req.DepositType,
		TimeStart:   req.TimeStart,
		TimeEnd:     req.TimeEnd,
		Statuses:    statuses,
	}
	if req.OrderNo != "" {
		pbReq.OrderNo = &req.OrderNo
	}
	if req.ThirdPartyOrderNo != "" {
		pbReq.ThirdPartyOrderNo = &req.ThirdPartyOrderNo
	}
	if req.MemberAccount != "" {
		pbReq.MemberAccount = &req.MemberAccount
	}
	if req.AgentId > 0 {
		pbReq.AgentId = &req.AgentId
	}
	rpcResp, err := l.svcCtx.MemberDepositRpc.ListMemberDepositOrders(l.ctx, pbReq)
	if err != nil {
		return nil, err
	}
	list := make([]types.MemberDepositRecordItem, 0, len(rpcResp.GetList()))
	for _, it := range rpcResp.GetList() {
		if it == nil {
			continue
		}
		list = append(list, types.MemberDepositRecordItem{
			Id:                   it.GetId(),
			OrderNo:              it.GetOrderNo(),
			MemberId:             it.GetMemberId(),
			MemberAccount:        it.GetMemberAccount(),
			MemberCode:           it.GetMemberCode(),
			DepositType:          it.GetDepositType(),
			DepositCurrency:      it.GetDepositCurrency(),
			DepositAmount:        it.GetDepositAmount(),
			FeeAmount:            it.GetFeeAmount(),
			ReceivedAmount:       it.GetReceivedAmount(),
			ActualReceivedAmount: it.GetActualReceivedAmount(),
			BonusAmount:          it.GetBonusRatio(),
			Status:               it.GetStatus(),
			CreateAt:             it.GetCreateAt(),
			AuditedAt:            it.GetAuditedAt(),
			ThirdPartyOrderNo:    it.GetThirdPartyOrderNo(),
		})
	}
	return &types.ListMemberDepositRecordsResp{List: list, Total: rpcResp.GetTotal()}, nil
}
