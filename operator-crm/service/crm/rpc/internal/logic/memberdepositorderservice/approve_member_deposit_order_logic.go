package memberdepositorderservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/constants"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
)

type ApproveMemberDepositOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewApproveMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ApproveMemberDepositOrderLogic {
	return &ApproveMemberDepositOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 审核通过
func (l *ApproveMemberDepositOrderLogic) ApproveMemberDepositOrder(in *memberdepositorderpb.ApproveMemberDepositOrderReq) (resp *memberdepositorderpb.ApproveMemberDepositOrderResp, err error) {
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	// 查询更新前的订单状态，用于审计 before 快照
	before, err := l.svcCtx.Finance.GetMemberDepositOrderBrief(l.ctx, in.OrderId)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	var memberCode string

	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.deposit-order.approve", &err, func(error) audit.Operation {
		op := audit.Operation{
			TargetType: audit.TargetMemberDepositOrder,
		}
		if err == nil && resp != nil {
			op.TargetID = resp.OrderNo
			op.Before = map[string]any{
				"status":     before.Status,
				"reviewerId": before.ReviewerId,
			}
			op.After = map[string]any{
				"status":     resp.Status,
				"memberId":   resp.MemberId,
				"memberCode": memberCode,
				"note":       in.GetAuditNotes(),
			}
		}
		return op
	})()

	resp, err = l.svcCtx.Finance.ApproveMemberDepositOrder(l.ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	// 仅在最终通过（status=4）时查询 memberGlobalId 供调用方触发钱包入账；二审流转不触发
	if resp.Status != int32(constants.DepositOrderStatusApproved) {
		return resp, nil
	}

	// 查询会员 global_id 和 memberCode，失败降级为空串
	claims := ctxdata.ClaimsFromCtx(l.ctx)
	if claims != nil {
		globalID, code, gErr := l.svcCtx.Member.GetMemberGlobalIDAndCode(l.ctx, claims.OperatorCode, resp.MemberId)
		if gErr != nil {
			l.Errorf("[审核通过] 查询会员 global_id 失败，member_id=%d err=%v", resp.MemberId, gErr)
		} else {
			resp.MemberGlobalId = globalID
			memberCode = code
		}
	}

	return resp, nil
}
