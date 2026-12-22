package activityservicelogic

import (
	"context"
	"strings"
	"time"

	"oa.98ent.com/p9/common/audit"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	workerOrder "oa.98ent.com/p9/operator-activity/modules/worker/order"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"

	"github.com/zeromicro/go-zero/core/logx"
)

type ClaimOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewClaimOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ClaimOrderLogic {
	return &ClaimOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ClaimOrder 会员领取活动奖励：校验归属与待领取状态后发送 Temporal 领取信号
func (l *ClaimOrderLogic) ClaimOrder(in *activitypb.ClaimActivityOrderReq) (resp *activitypb.ClaimActivityOrderResp, err error) {
	var snapshots audit.Snapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "activity.order.claim", &err, func(result error) audit.Operation {
		return snapshots.Operation(audit.TargetActivityOrder, result)
	})()

	claims, ok := ctxdata.OperatorClaimsFromCtx(l.ctx)
	if !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}

	orderNo := strings.TrimSpace(in.GetOrderNo())
	memberCode := strings.TrimSpace(in.GetMemberCode())
	if orderNo == "" || memberCode == "" {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}

	ctx := ctxdata.WithClaims(l.ctx, claims)
	repo := repository.New(l.svcCtx.DB, l.svcCtx.MemberRpc, l.svcCtx.DepositRpc, nil, nil)
	order, err := repo.GetOrderByOrderNo(ctx, orderNo)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, xerr.RpcErr(xerr.EntNotFound(i18n.OrderNotFound, err))
		}
		return nil, xerr.RpcErr(err)
	}
	if order.OperatorCode != claims.OperatorCode || order.MemberCode != memberCode {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}
	snapshots.TargetID = order.OrderNo
	if order.Status != types.OrderStatusPendingClaim {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.OrderNotPendingClaim))
	}
	if !order.ClaimExp.IsZero() && time.Now().After(order.ClaimExp) {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.OrderClaimExpired))
	}

	// 检测活动领取条件限制
	_, err = repo.CheckClaimLimit(ctx, order.ActivityID, order.MemberCode)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	if err := workerOrder.UserClaimSignal(order.OperatorCode, order.OrderNo, types.ClaimTypeAdmin); err != nil {
		return nil, xerr.RpcErr(err)
	}
	if l.svcCtx.LogCenterRpc != nil {
		snapshots.After = auditOrderSnapshot(ctx, l.svcCtx, order)
	}
	return &activitypb.ClaimActivityOrderResp{OrderNo: order.OrderNo}, nil
}
