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

type ReleaseMemberDepositOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewReleaseMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReleaseMemberDepositOrderLogic {
	return &ReleaseMemberDepositOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 释放审核
func (l *ReleaseMemberDepositOrderLogic) ReleaseMemberDepositOrder(in *memberdepositorderpb.ReleaseMemberDepositOrderReq) (resp *memberdepositorderpb.ReleaseMemberDepositOrderResp, err error) {
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	// 查询更新前的订单状态，用于审计 before 快照
	before, err := l.svcCtx.Finance.GetMemberDepositOrderBrief(l.ctx, in.OrderId)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.deposit-order.release", &err, func(error) audit.Operation {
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
				"reviewerId": 0,
			}
		}
		return op
	})()

	resp, err = l.svcCtx.Finance.ReleaseMemberDepositOrder(l.ctx, in.OrderId)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
