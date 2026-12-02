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

type ClaimMemberDepositOrderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 领取审核
func NewClaimMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ClaimMemberDepositOrderLogic {
	return &ClaimMemberDepositOrderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ClaimMemberDepositOrderLogic) ClaimMemberDepositOrder(req *types.MemberDepositOrderActionReq) (*types.MemberDepositOrderActionResp, error) {
	rpcResp, err := l.svcCtx.MemberDepositOrderRpc.ClaimMemberDepositOrder(l.ctx, &memberdepositorderpb.ClaimMemberDepositOrderReq{
		OrderId: req.OrderId,
	})
	if err != nil {
		return nil, err
	}
	return &types.MemberDepositOrderActionResp{
		OrderId: rpcResp.GetOrderId(),
		Status:  rpcResp.GetStatus(),
	}, nil
}
