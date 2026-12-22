package order

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/activityorder"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

type OrderActivities struct {
	client    *ent.Client
	publisher *repository.KafkaPublisher
}

// TimeoutCancelOrder 超时取消订单活动
func (a *OrderActivities) TimeoutCancelOrder(ctx context.Context, order CreateOrderReq, td time.Duration) (err error) {
	// 设置分站编码
	ctx = ctxdata.WithOperatorCode(ctx, order.OperatorCode)

	logx.Debugf("[activity][worker][order] 执行超时取消订单: 订单号=%s, 超时时间=%v", order.OrderNo, td)
	logx.Debugf("[activity][worker][order] 超时取消订单: order_no=%s 原状态=%d 目标状态=%d", order.OrderNo, order.Status, types.OrderStatusExpired)

	err = a.client.ActivityOrder.Update().
		Where(activityorder.OrderNo(order.OrderNo)).
		SetStatus(int(types.OrderStatusExpired)).
		SetPayoutStatus(int(types.PayoutStatusProcessing)).
		SetRemark("活动订单用户超时未领取").
		Exec(ctx)
	if err != nil {
		logx.Errorf("[activity][worker][order] 更新订单状态失败: %v", err)
		return err
	}

	// 发布待处理消息，由 payout consumer 累加已过期金额并置 payout_status 已处理
	ao := &types.ActivityOrder{
		ID:           order.ID,
		OrderNo:      order.OrderNo,
		OperatorCode: order.OperatorCode,
		ActivityID:   order.ActivityID,
		MemberID:     order.MemberID,
		MemberCode:   order.MemberCode,
		GlobalID:     order.GlobalID,
		AgentID:      order.AgentID,
		RewardsTotal: order.RewardsTotal,
		ClaimExp:     order.ClaimExp,
		PayoutAt:     order.PayoutAt,
		PayoutMode:   order.PayoutMode,
		PayoutTiming: order.PayoutTiming,
		Status:       types.OrderStatusExpired,
		CreatedAt:    order.CreatedAt,
		Remark:       order.Remark,
	}
	if err := a.publisher.PublishOrderPending(ctx, ao); err != nil {
		logx.Errorf("[activity][worker][order] 活动订单过期待处理消息失败 订单号=%s err=%v（订单状态已变更为过期，待 Temporal 重试投递）", order.OrderNo, err)
		return err
	}
	return nil
}

// TimeoutAutoClaimOrder 超时自动领取订单活动
func (a *OrderActivities) TimeoutAutoClaimOrder(ctx context.Context, order CreateOrderReq, td time.Duration) error {
	// 设置分站编码
	ctx = ctxdata.WithOperatorCode(ctx, order.OperatorCode)

	logx.Debugf("[activity][worker][order]执行超时自动领取订单: 订单号=%s, 超时时间=%v", order.OrderNo, td)
	return a.settlePayout(ctx, order, "活动订单用户超时自动领取", types.ClaimTypeAuto)
}

// ClaimOrder 用户手动领取
func (a *OrderActivities) ClaimOrder(ctx context.Context, order CreateOrderReq, claimType types.ClaimType) error {
	// 设置分站编码
	ctx = ctxdata.WithOperatorCode(ctx, order.OperatorCode)

	logx.Debugf("[activity][worker][order]执行用户领取订单: 订单号=%s, 领取方式=%s", order.OrderNo, claimType.String())
	remark := order.Remark
	if remark == "" {
		remark = claimType.String()
	}
	return a.settlePayout(ctx, order, remark, claimType)
}

// PendingClaimOrder 待领取订单（同时回写按配置时长重算的 claim_exp）
func (a *OrderActivities) PendingClaimOrder(ctx context.Context, order CreateOrderReq) error {
	// 设置分站编码
	ctx = ctxdata.WithOperatorCode(ctx, order.OperatorCode)

	logx.Debugf("[activity][worker][order]订单更新为待领取状态: 订单号=%s claim_exp=%v", order.OrderNo, order.ClaimExp)

	upd := a.client.ActivityOrder.Update().
		Where(activityorder.OrderNo(order.OrderNo)).
		SetStatus(int(order.Status)).
		SetRemark("订单更新为待领取状态")
	if !order.ClaimExp.IsZero() {
		upd = upd.SetClaimExpireAt(order.ClaimExp)
	}
	if err := upd.Exec(ctx); err != nil {
		logx.Errorf("[activity][worker][order]更新订单状态失败: %v", err)
		return err
	}
	return nil
}

// AuditOrder 订单审核
func (a *OrderActivities) AuditOrder(ctx context.Context, order CreateOrderReq) error {
	// 设置分站编码
	ctx = ctxdata.WithOperatorCode(ctx, order.OperatorCode)

	logx.Debugf("[activity][worker][order]执行订单审核: 订单号=%s", order.OrderNo)

	err := a.client.ActivityOrder.Update().
		Where(activityorder.OrderNo(order.OrderNo)).
		SetStatus(int(order.Status)).
		SetRemark(order.Remark).
		Exec(ctx)
	if err != nil {
		logx.Errorf("[activity][worker][order]更新订单状态失败: %v", err)
		return err
	}
	return nil
}

// DisburseOrder 自动派发到账（含次日 Timer 到期后）
func (a *OrderActivities) DisburseOrder(ctx context.Context, order CreateOrderReq) error {
	// 设置分站编码
	ctx = ctxdata.WithOperatorCode(ctx, order.OperatorCode)
	logx.Debugf("[activity][worker][order]执行自动派发到账: 订单号=%s", order.OrderNo)
	return a.settlePayout(ctx, order, "自动派发到账", types.ClaimTypeAuto)
}

// settlePayout 订单到账：更新状态、增加余额、累加领取统计（按订单幂等，可安全重试）
func (a *OrderActivities) settlePayout(ctx context.Context, order CreateOrderReq, remark string, claimType types.ClaimType) error {
	logx.Debugf("[activity][worker][order]订单到账更新: order_no=%s claim_type=%d payout_at=%v", order.OrderNo, claimType, order.PayoutAt)
	// 更新订单状态为已到账
	upd := a.client.ActivityOrder.Update().
		Where(activityorder.OrderNo(order.OrderNo), activityorder.StatusNEQ(int(order.Status))).
		SetStatus(int(order.Status)).
		SetPayoutStatus(int(types.PayoutStatusProcessing)).
		SetClaimType(int(claimType)).
		SetRemark(remark)
	if !order.PayoutAt.IsZero() {
		upd = upd.SetPayoutAt(order.PayoutAt)
	}
	n, err := upd.Save(ctx)

	if n <= 0 {
		logx.Errorf("[activity][worker][order]订单到账失败 订单号=%s, 影响行数 %d 条", order.OrderNo, n)
	}

	if err != nil {
		logx.Errorf("[activity][worker][order]订单到账失败 订单号=%s err=%v", order.OrderNo, err)
		return err
	}

	// 活动订单奖励派发消息
	ao := &types.ActivityOrder{
		ID:           order.ID,
		OrderNo:      order.OrderNo,
		OperatorCode: order.OperatorCode,
		ActivityID:   order.ActivityID,
		MemberID:     order.MemberID,
		MemberCode:   order.MemberCode,
		GlobalID:     order.GlobalID,
		AgentID:      order.AgentID,
		RewardsTotal: order.RewardsTotal,
		ClaimExp:     order.ClaimExp,
		PayoutAt:     order.PayoutAt,
		PayoutMode:   order.PayoutMode,
		PayoutTiming: order.PayoutTiming,
		ClaimType:    claimType,
		Status:       order.Status,
		CreatedAt:    order.CreatedAt,
		Remark:       order.Remark,
	}
	if err := a.publisher.PublishOrderPending(ctx, ao); err != nil {
		logx.Errorf("[activity][worker][order]活动订单过期待处理消息失败 订单号=%s err=%v（订单状态已变更为过期，待 Temporal 重试投递）", order.OrderNo, err)
		return err
	}
	return nil
}
