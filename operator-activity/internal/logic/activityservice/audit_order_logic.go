package activityservicelogic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"oa.98ent.com/p9/common/audit"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository/admin"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	// 审核通过
	auditActionPass int32 = 1
	// 审核拒绝
	auditActionReject int32 = 2
)

type AuditOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewAuditOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AuditOrderLogic {
	return &AuditOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// AuditOrder 活动订单审核：通过或拒绝
func (l *AuditOrderLogic) AuditOrder(in *activitypb.AuditActivityOrderReq) (resp *activitypb.AuditActivityOrderResp, err error) {
	var snapshots audit.Snapshots
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "activity.order.audit", &err, func(result error) audit.Operation {
		return snapshots.Operation(audit.TargetActivityOrder, result)
	})()

	// 验证操作员身份
	claims, ok := ctxdata.OperatorClaimsFromCtx(l.ctx)
	if !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}
	orderNo := strings.TrimSpace(in.GetOrderNo())
	if orderNo == "" {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}

	repo := repository.New(l.svcCtx.DB, nil, nil, nil, nil)
	order, err := repo.GetOrderByOrderNo(l.ctx, orderNo)
	if err != nil {
		return nil, auditOrderErr(err)
	}
	if order.OperatorCode == claims.OperatorCode {
		snapshots.TargetID = order.OrderNo
	}
	beforeStatus := order.Status
	// 根据会员编号获取会员信息
	memberInfoReq := &memberpb.GetMemberContextRequest{MemberCode: order.MemberCode}
	member, err := l.svcCtx.MemberRpc.GetBasicInfo(ctxdata.WithClaims(l.ctx, claims), memberInfoReq)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	order.MemberID = member.Id
	order.GlobalID = member.GlobalId

	remark := strings.TrimSpace(in.GetRemark())
	adminServ := admin.NewService(l.svcCtx.DB)
	now := time.Now()
	switch in.GetAction() {
	case auditActionPass:
		if err := l.approve(adminServ, order, remark, claims.UserID, now); err != nil {
			return nil, err
		}
	case auditActionReject:
		if remark == "" {
			remark = "人工审核拒绝"
		}
		if err := adminServ.RejectActivityOrder(l.ctx, order.ID, remark, claims.UserID, now); err != nil {
			return nil, auditOrderErr(err)
		}
		order.Status = types.OrderStatusRejected
	default:
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}
	if l.svcCtx.LogCenterRpc != nil && snapshots.TargetID != "" {
		snapshots.Before = map[string]any{"status": beforeStatus}
		snapshots.After = auditOrderSnapshot(l.ctx, l.svcCtx, order)
		snapshots.After["action"] = in.GetAction()
		snapshots.After["status"] = order.Status
	}
	return &activitypb.AuditActivityOrderResp{OrderNo: orderNo}, nil
}

// approve 审核通过逻辑处理
func (l *AuditOrderLogic) approve(adminServ *admin.AdminService, order *types.ActivityOrder, remark string, approverUID int64, now time.Time) error {
	if l.svcCtx.ActivityRuntime == nil {
		return xerr.RpcErr(xerr.BadRequest(i18n.ActivityEngineDisabled))
	}
	if order.Status != types.OrderStatusPendingAudit {
		return xerr.RpcErr(xerr.BadRequest(i18n.OrderNotPending))
	}
	logx.Debugf("审核订单: 获取活动信息 activity_id=%d order_no=%s", order.ActivityID, order.OrderNo)
	activity, err := repository.New(l.svcCtx.DB, nil, nil, nil, nil).GetActivity(l.ctx, order.ActivityID)
	if err != nil {
		return auditOrderErr(err)
	}
	// 流水线工厂
	factory := l.svcCtx.ActivityRuntime.PipelineFactory(activity.Type)
	if factory == nil {
		return xerr.RpcErr(xerr.BadRequest(i18n.InvalidType))
	}
	// 构建发放流水线 奖励发放策略
	payout := factory.BuildPipeline(activity).Payout()
	if payout == nil {
		return xerr.RpcErr(xerr.BadRequest(i18n.InvalidType))
	}
	logx.Debugf("审核订单: 构建派发流水线 activity_type=%d payout_mode=%d", activity.Type, order.PayoutMode)

	if remark == "" {
		remark = "人工审核通过"
	}
	order.Status = types.OrderStatusApproved
	order.Remark = remark
	order.ApprovedAt = now
	order.ApproverUID = approverUID
	payout.Apply(l.ctx, order)
	logx.Debugf("审核订单: 应用派发策略 order_no=%s payout_timing=%d claim_exp=%v",
		order.OrderNo, order.PayoutTiming, order.ClaimExp)

	if err := adminServ.ApproveActivityOrder(l.ctx, admin.ApproveActivityOrderInput{
		ID:           order.ID,
		OrderNo:      order.OrderNo,
		Status:       order.Status,
		Remark:       order.Remark,
		ApproverUID:  order.ApproverUID,
		ApprovedAt:   order.ApprovedAt,
		PayoutMode:   int(order.PayoutMode),
		PayoutTiming: int(order.PayoutTiming),
		// PayoutAt:     order.PayoutAt, // 这时的PayoutAt是可领取时间代码内部判断使用，不能作为实际发放时间
		ClaimExp: order.ClaimExp,
	}); err != nil {
		return auditOrderErr(err)
	}
	// 执行奖励发放计划策略
	if err := payout.Schedule(l.ctx, order); err != nil {
		logx.Errorf("审核订单: Schedule 失败，回滚待审核 order_no=%s status=%d err=%v",
			order.OrderNo, order.Status, err)
		if rbErr := adminServ.RevertApproveToPendingAudit(l.ctx, order.ID, order.Status); rbErr != nil {
			logx.Errorf("审核订单: Schedule 失败后回滚待审核也失败 order_no=%s revert_err=%v schedule_err=%v",
				order.OrderNo, rbErr, err)
			return xerr.RpcErr(fmt.Errorf("schedule failed: %w; revert failed: %v", err, rbErr))
		}
		order.Status = types.OrderStatusPendingAudit
		return xerr.RpcErr(err)
	}
	return nil
}

// auditOrderErr 审核订单错误处理
func auditOrderErr(err error) error {
	switch {
	case ent.IsNotFound(err):
		return xerr.RpcErr(xerr.EntNotFound(i18n.OrderNotFound, err))
	case errors.Is(err, admin.ErrOrderNotPending):
		return xerr.RpcErr(xerr.BadRequest(i18n.OrderNotPending))
	default:
		return xerr.RpcErr(err)
	}
}
