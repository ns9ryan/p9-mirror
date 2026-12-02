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

type UnfreezeMemberDepositOrderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 解冻订单
func NewUnfreezeMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UnfreezeMemberDepositOrderLogic {
	return &UnfreezeMemberDepositOrderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UnfreezeMemberDepositOrderLogic) UnfreezeMemberDepositOrder(req *types.MemberDepositOrderAuditReq) (*types.MemberDepositOrderActionResp, error) {
	pbReq := &memberdepositorderpb.UnfreezeMemberDepositOrderReq{
		OrderId: req.OrderId,
	}
	if req.Notes != "" {
		pbReq.UnfreezeNotes = &req.Notes
	}
	rpcResp, err := l.svcCtx.MemberDepositOrderRpc.UnfreezeMemberDepositOrder(l.ctx, pbReq)
	if err != nil {
		return nil, err
	}
	return &types.MemberDepositOrderActionResp{
		OrderId: rpcResp.GetOrderId(),
		Status:  rpcResp.GetStatus(),
	}, nil
}
