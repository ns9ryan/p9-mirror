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

type RejectMemberDepositOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewRejectMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RejectMemberDepositOrderLogic {
	return &RejectMemberDepositOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 审核拒绝
func (l *RejectMemberDepositOrderLogic) RejectMemberDepositOrder(in *memberdepositorderpb.RejectMemberDepositOrderReq) (resp *memberdepositorderpb.RejectMemberDepositOrderResp, err error) {
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	// 查询更新前的订单状态，用于审计 before 快照
	before, err := l.svcCtx.Finance.GetMemberDepositOrderBrief(l.ctx, in.OrderId)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.deposit-order.reject", &err, func(error) audit.Operation {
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
				"status": resp.Status,
				"note":   in.GetAuditNotes(),
			}
		}
		return op
	})()

	resp, err = l.svcCtx.Finance.RejectMemberDepositOrder(l.ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
