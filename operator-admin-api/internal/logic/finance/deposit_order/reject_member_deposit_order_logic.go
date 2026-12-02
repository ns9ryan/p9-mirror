// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package deposit_order

import (
	"context"

	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type RejectMemberDepositOrderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 审核拒绝
func NewRejectMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RejectMemberDepositOrderLogic {
	return &RejectMemberDepositOrderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *RejectMemberDepositOrderLogic) RejectMemberDepositOrder(req *types.MemberDepositOrderRejectReq) (*types.MemberDepositOrderActionResp, error) {
	rpcResp, err := l.svcCtx.MemberDepositOrderRpc.RejectMemberDepositOrder(l.ctx, &memberdepositorderpb.RejectMemberDepositOrderReq{
		OrderId:    req.OrderId,
		AuditNotes: req.Notes,
	})
	if err != nil {
		return nil, err
	}
	return &types.MemberDepositOrderActionResp{
		OrderId: rpcResp.GetOrderId(),
		Status:  rpcResp.GetStatus(),
	}, nil
}
