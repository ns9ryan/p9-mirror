package memberdepositorderservicelogic

import (
	"context"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/constants"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
)

type ConfirmDepositCreditedLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewConfirmDepositCreditedLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ConfirmDepositCreditedLogic {
	return &ConfirmDepositCreditedLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 确认钱包入账成功，更新 wallet_credit_status=1 并返回 Kafka 事件所需字段
func (l *ConfirmDepositCreditedLogic) ConfirmDepositCredited(in *memberdepositorderpb.ConfirmDepositCreditedReq) (resp *memberdepositorderpb.ConfirmDepositCreditedResp, err error) {
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest("common.invalidParam")
	}

	// 查询更新前的钱包入账状态，用于审计 before 快照
	before, err := l.svcCtx.Finance.GetMemberDepositOrderBrief(l.ctx, in.OrderId)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.deposit-order.confirm-credited", &err, func(error) audit.Operation {
		op := audit.Operation{
			TargetType: audit.TargetMemberDepositOrder,
		}
		if err == nil && resp != nil {
			op.TargetID = before.OrderNo
			op.Before = map[string]any{
				"walletCreditStatus": before.WalletCreditStatus,
			}
			op.After = map[string]any{
				"walletCreditStatus": resp.WalletCreditStatus,
				"memberCode":         resp.MemberCode,
				"depositCount":       resp.DepositCount,
			}
		}
		return op
	})()

	data, err := l.svcCtx.Finance.ConfirmDepositCredited(l.ctx, in.OrderId)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	// 同步查询 memberCode 和 depositCount，供 admin-api 侧投递 DepositOrderApprovedEvent
	var memberCode string
	var depositCount int64

	claims := ctxdata.ClaimsFromCtx(l.ctx)
	if claims != nil {
		_, code, gErr := l.svcCtx.Member.GetMemberGlobalIDAndCode(l.ctx, claims.OperatorCode, data.MemberID)
		if gErr != nil {
			l.Errorf("[确认入账] 查询会员 code 失败，降级为空串: member_id=%d err=%v", data.MemberID, gErr)
			return nil, gErr
		} else {
			memberCode = code
		}
	}

	_, cnt, cntErr := l.svcCtx.Finance.GetMemberDepositSummary(l.ctx, data.MemberID, 0, 0)
	if cntErr != nil {
		l.Errorf("[确认入账] 查询存款次数失败，降级为 0: member_id=%d err=%v", data.MemberID, cntErr)
		return nil, cntErr
	} else {
		depositCount = cnt
	}

	resp = &memberdepositorderpb.ConfirmDepositCreditedResp{
		OrderId:            data.OrderID,
		WalletCreditStatus: int32(constants.DepositOrderWalletCreditSuccess),
		MemberCode:         memberCode,
		DepositCount:       depositCount,
	}
	return resp, nil
}
