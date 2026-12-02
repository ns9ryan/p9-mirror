// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package deposit_order

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-admin-api/internal/constants"
	"oa.98ent.com/p9/operator-admin-api/internal/kafka"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/depositpb"
)

type ApproveMemberDepositOrderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 审核通过
func NewApproveMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ApproveMemberDepositOrderLogic {
	return &ApproveMemberDepositOrderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ApproveMemberDepositOrderLogic) ApproveMemberDepositOrder(req *types.MemberDepositOrderAuditReq) (*types.MemberDepositOrderActionResp, error) {
	pbReq := &memberdepositorderpb.ApproveMemberDepositOrderReq{
		OrderId: req.OrderId,
	}
	if req.Notes != "" {
		pbReq.AuditNotes = &req.Notes
	}
	rpcResp, err := l.svcCtx.MemberDepositOrderRpc.ApproveMemberDepositOrder(l.ctx, pbReq)
	if err != nil {
		return nil, err
	}

	// 仅最终通过（status=4）时执行入账流程；二审流转（status=12）不触发。
	if rpcResp.GetStatus() != constants.DepositOrderStatusApproved {
		return &types.MemberDepositOrderActionResp{
			OrderId: rpcResp.GetOrderId(),
			Status:  rpcResp.GetStatus(),
		}, nil
	}

	// 步骤 1：同步入账 — 失败直接 return error，wallet_credit_status 保持 0 可追查重试
	if err = l.creditDepositWallet(rpcResp); err != nil {
		return nil, err
	}

	// 步骤 2：确认入账状态，同时取回 memberCode + depositCount — 失败记日志，不阻塞
	confirmResp, confirmErr := l.svcCtx.MemberDepositOrderRpc.ConfirmDepositCredited(l.ctx, &memberdepositorderpb.ConfirmDepositCreditedReq{
		OrderId: rpcResp.GetOrderId(),
	})
	if confirmErr != nil {
		l.Errorw("confirm deposit credited failed",
			logx.Field("order_id", rpcResp.GetOrderId()),
			logx.Field("err", confirmErr),
		)
	}

	// 步骤 3：活动 Kafka 事件（DepositOrderApprovedEvent）— 仅 confirm 成功时投递
	if confirmErr == nil && confirmResp != nil {
		operatorCode := ""
		if claims := ctxdata.ClaimsFromCtx(l.ctx); claims != nil {
			operatorCode = claims.OperatorCode
		}
		l.svcCtx.KafkaEventHandler.PublishDepositOrderApprovedEvent(l.ctx, kafka.DepositApprovedEventInput{
			OperatorCode:         operatorCode,
			MemberID:             rpcResp.GetMemberId(),
			MemberCode:           confirmResp.GetMemberCode(),
			OrderID:              rpcResp.GetOrderId(),
			OrderNo:              rpcResp.GetOrderNo(),
			Amount:               rpcResp.GetDepositAmount(),
			ActualReceivedAmount: rpcResp.GetActualReceivedAmount(),
			Currency:             rpcResp.GetSiteCurrency(),
			DepositCount:         int(confirmResp.GetDepositCount()),
			ClientType:           1, // PC Web
			MemberGlobalID:       rpcResp.GetMemberGlobalId(),
		})

		// 步骤 4：推荐人存款 Kafka 事件 — 在入账确认后触发，失败维持降级策略（只记日志）
		l.svcCtx.KafkaEventHandler.PublishReferralRegisteredDepositEvent(
			l.ctx,
			rpcResp.GetMemberId(),
			operatorCode,
			time.Unix(rpcResp.GetApprovedAt(), 0),
		)
	}

	return &types.MemberDepositOrderActionResp{
		OrderId: rpcResp.GetOrderId(),
		Status:  rpcResp.GetStatus(),
	}, nil
}

// creditDepositWallet 审核终态通过后向钱包服务发起存款本金入账。
// operation_id 由订单号通过 SHA-1 命名空间 UUID 确定性生成，保证接口幂等。
func (l *ApproveMemberDepositOrderLogic) creditDepositWallet(resp *memberdepositorderpb.ApproveMemberDepositOrderResp) error {
	if resp.GetMemberGlobalId() == "" {
		return xerr.Err(http.StatusInternalServerError, "member global id missing for wallet credit")
	}
	if resp.GetOrderNo() == "" || resp.GetSiteCurrency() == "" {
		return xerr.Err(http.StatusInternalServerError, "order info missing for wallet credit")
	}
	if resp.GetActualReceivedAmount() <= 0 {
		return xerr.Err(http.StatusInternalServerError, "actual received amount invalid for wallet credit")
	}

	operationID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("agent_deposit_credit:"+resp.GetOrderNo()))

	_, err := l.svcCtx.MemberWalletRpc.DepositCredit(l.ctx, &depositpb.DepositCreditRequest{
		MemberGlobalId: resp.GetMemberGlobalId(),
		OperationId:    operationID.String(),
		DepositOrderNo: resp.GetOrderNo(),
		CurrencyCode:   resp.GetSiteCurrency(),
		Amount:         resp.GetActualReceivedAmount(),
	})
	if err != nil {
		l.Errorw("agent deposit wallet credit failed",
			logx.Field("order_no", resp.GetOrderNo()),
			logx.Field("member_global_id", resp.GetMemberGlobalId()),
			logx.Field("amount", resp.GetActualReceivedAmount()),
			logx.Field("err", err),
		)
		return xerr.Err(http.StatusBadGateway, "wallet credit failed")
	}
	return nil
}
