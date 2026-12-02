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

type ReleaseMemberDepositOrderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 释放审核
func NewReleaseMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReleaseMemberDepositOrderLogic {
	return &ReleaseMemberDepositOrderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ReleaseMemberDepositOrderLogic) ReleaseMemberDepositOrder(req *types.MemberDepositOrderActionReq) (*types.MemberDepositOrderActionResp, error) {
	rpcResp, err := l.svcCtx.MemberDepositOrderRpc.ReleaseMemberDepositOrder(l.ctx, &memberdepositorderpb.ReleaseMemberDepositOrderReq{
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
