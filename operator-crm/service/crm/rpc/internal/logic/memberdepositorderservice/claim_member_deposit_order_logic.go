package memberdepositorderservicelogic

import (
	"context"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
)

type ClaimMemberDepositOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewClaimMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ClaimMemberDepositOrderLogic {
	return &ClaimMemberDepositOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 领取审核
func (l *ClaimMemberDepositOrderLogic) ClaimMemberDepositOrder(in *memberdepositorderpb.ClaimMemberDepositOrderReq) (resp *memberdepositorderpb.ClaimMemberDepositOrderResp, err error) {
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	// 查询更新前的订单状态，用于审计 before 快照
	before, err := l.svcCtx.Finance.GetMemberDepositOrderBrief(l.ctx, in.OrderId)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.deposit-order.claim", &err, func(error) audit.Operation {
		op := audit.Operation{
			TargetType: audit.TargetMemberDepositOrder,
		}
		if err == nil && resp != nil {
			op.TargetID = before.OrderNo
			op.Before = map[string]any{
				"status":     before.Status,
				"reviewerId": before.ReviewerId,
			}
			op.After = map[string]any{
				"status":     resp.Status,
				"reviewerId": resp.ReviewerId,
			}
		}
		return op
	})()

	resp, err = l.svcCtx.Finance.ClaimMemberDepositOrder(l.ctx, in.OrderId)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
