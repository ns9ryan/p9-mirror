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

type FreezeMemberDepositOrderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 冻结订单
func NewFreezeMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *FreezeMemberDepositOrderLogic {
	return &FreezeMemberDepositOrderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *FreezeMemberDepositOrderLogic) FreezeMemberDepositOrder(req *types.MemberDepositOrderAuditReq) (*types.MemberDepositOrderActionResp, error) {
	pbReq := &memberdepositorderpb.FreezeMemberDepositOrderReq{
		OrderId: req.OrderId,
	}
	if req.Notes != "" {
		pbReq.FreezeNotes = &req.Notes
	}
	rpcResp, err := l.svcCtx.MemberDepositOrderRpc.FreezeMemberDepositOrder(l.ctx, pbReq)
	if err != nil {
		return nil, err
	}
	return &types.MemberDepositOrderActionResp{
		OrderId: rpcResp.GetOrderId(),
		Status:  rpcResp.GetStatus(),
	}, nil
}
