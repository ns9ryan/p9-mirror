package consumer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/queue"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xkafka"
	"oa.98ent.com/p9/common/xkafka/topic"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/activityorder"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/perr"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-activity/pkg/database"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/rewardpb"
)

// PayoutRun 启动活动订单奖励派发消费携程
func PayoutRun(servCtx *svc.ServiceContext) queue.MessageQueue {
	// 获取Kafka消费配置
	conf := GetOrderPendingKqConf(servCtx.Config.KafkaConfig.ACLPrefix + strings.Replace(servCtx.Config.Name, "rpc", "engine", 1))
	AdditionalKqConfig(&conf, servCtx)
	// kafka brokers 不能为空
	if len(conf.Brokers) == 0 {
		logx.Errorf("[activity][payout] kafka brokers is empty")
		return nil
	}
	// 消费Kafka消息, 解码 payload统一封装到 xkafka.Payload 中
	q := xkafka.Consume(conf, func(ctx context.Context, msg xkafka.Message) error {
		logx.Debugf("[activity][kq] consume message payout=%s topic=%s partition=%d offset=%d key=%s value=%s",
			conf.Name, conf.Topic, msg.Partition, msg.Offset, msg.Key, msg.Value)
		// 解码 payload统一封装到 xkafka.Payload 中
		payload, err := xkafka.DecodePayload([]byte(msg.Value))
		if err != nil {
			logx.Errorf("[activity][payout] decode payload error plugin=%s topic=%s partition=%d offset=%d err=%v",
				"payout", conf.Topic, msg.Partition, msg.Offset, err)
			return nil
		}
		// 将xkafka.Payload 转换为 types.Payload
		payloadNew := types.Payload{
			ID:        payload.ID,
			Name:      payload.Name,
			Data:      payload.Data,
			Timestamp: payload.Timestamp,
			V:         payload.V,
			Ext:       payload.Ext,
		}
		// 处理活动订单奖励派发
		if err := payoutHandle(servCtx, payloadNew); err != nil {
			if perr.IsPermanent(err) {
				logx.Errorf("[activity][payout] permanent error topic=%s partition=%d offset=%d err=%v",
					conf.Topic, msg.Partition, msg.Offset, err)
				return nil
			}
			logx.Errorf("[activity][payout] retryable error topic=%s partition=%d offset=%d err=%v",
				conf.Topic, msg.Partition, msg.Offset, err)
			return err
		}
		return nil
	})

	logx.Infof("[activity][payout]活动订单奖励派发消费携程启动成功: %s", conf.Group)

	return q
}

// 活动订单奖励派发处理
func payoutHandle(servCtx *svc.ServiceContext, p types.Payload) error {
	opp, err := parsePayload(p)
	if err != nil {
		return err
	}
	logx.Debugf("[activity][payout] 开始处理派发 order_no=%s operator_code=%s amount=%d", opp.OrderNo, opp.OperatorCode, opp.Amount)

	if opp.OperatorCode == "" {
		// opp.OperatorCode = "OP_617E72"
		return perr.Permanent(errors.New("缺少分站编码，无法派发奖励"))
	}
	// 上下文设置分站编码, 用于DB查询及后续调用钱包 ActivityReward 入账
	ctx := ctxdata.WithOperatorCode(context.Background(), opp.OperatorCode)
	order, err := servCtx.DB.ActivityOrder.Query().Where(activityorder.OrderNo(opp.OrderNo)).First(ctx)
	if err != nil {
		return err
	}

	// 已处理：幂等成功
	if order.PayoutStatus == int(types.PayoutStatusProcessed) {
		logx.Debugf("[activity][payout] 订单奖励已派发过, 订单号=%s, 状态=%d", opp.OrderNo, order.PayoutStatus)
		return nil
	}
	// 订单奖励派发状态不是处理中，则直接返回
	if order.PayoutStatus != int(types.PayoutStatusProcessing) {
		return perr.Permanent(fmt.Errorf("订单奖励派发状态不是处理中, 订单号=%s, 状态=%d", opp.OrderNo, order.PayoutStatus))
	}

	amount := order.RewardsTotal
	if opp.Amount > 0 && opp.Amount != amount {
		return perr.Permanent(fmt.Errorf("订单奖励金额不匹配, 订单号=%s, 数据库金额=%d, 消息金额=%d", order.OrderNo, amount, opp.Amount))
	}

	logx.Debugf("[activity][payout] 订单状态快照 status=%d payout_status=%d order_no=%s", order.Status, order.PayoutStatus, order.OrderNo)
	switch order.Status {
	case int(types.OrderStatusPendingPayout):
		// 调用钱包 ActivityReward 入账
		if err := creditActivityReward(ctx, servCtx, opp, order, amount); err != nil {
			return err
		}
		return finalizePayout(ctx, servCtx.DB, order, amount, true)
	case int(types.OrderStatusExpired):
		return finalizePayout(ctx, servCtx.DB, order, amount, false)
	default:
		return perr.Permanent(fmt.Errorf("订单状态不支持派发处理: 订单号=%s, 状态=%d", order.OrderNo, order.Status))
	}
}

// creditActivityReward 调用钱包 ActivityReward 入账
func creditActivityReward(ctx context.Context, servCtx *svc.ServiceContext, opp *types.OrderPendingPayload, order *ent.ActivityOrder, amount int64) error {
	if amount <= 0 {
		return nil
	}
	if opp.GlobalID == "" {
		return perr.Permanent(errors.New("缺少会员全局ID，无法派发奖励"))
	}

	info, err := servCtx.OperatorBaseRpc.GetOperatorInfo(ctx, &operatorpb.GetOperatorInfoRequest{})
	if err != nil {
		return perr.Retryable(fmt.Errorf("获取分站结算币种失败: %w", err))
	}
	currency := info.GetSettlementCurrencyCode()
	if currency == "" {
		return perr.Permanent(errors.New("分站结算币种为空"))
	}

	// operationID := uuid.NewSHA1(constants.ActivityRewardNameSpaceOID, []byte(order.OrderNo)).String()
	operationID := uuid.New().String() // 使用随机UUID作为operationID 每次派发都是新的operationID防止钱包挂掉
	_, err = servCtx.OperatorWalletRpc.ActivityReward(ctx, &rewardpb.ActivityRewardRequest{
		MemberGlobalId:  opp.GlobalID,
		OperationId:     operationID,
		ActivityOrderNo: order.OrderNo,
		CurrencyCode:    currency,
		Amount:          amount,
	})
	if err != nil {
		return perr.Retryable(fmt.Errorf("活动奖励钱包入账失败: member_global_id=%s operation_id=%s activity_order_no=%s currency_code=%s amount=%d err=%v",
			opp.GlobalID, operationID, order.OrderNo, currency, amount, err))
	}
	return nil
}

// finalizePayout 事务内更新统计并 CAS 将 payout_status 置为已处理
func finalizePayout(ctx context.Context, client *ent.Client, order *ent.ActivityOrder, amount int64, claimed bool) error {
	logx.Debugf("[activity][payout] 落库派发结果 order_no=%s amount=%d claimed=%v", order.OrderNo, amount, claimed)
	return database.WithTx(ctx, client, func(tx *ent.Tx) error {
		var err error
		var newOrderStatus int
		if claimed {
			newOrderStatus = int(types.OrderStatusPaidOut)
			err = repository.IncrPromoClaimedTx(ctx, tx, order.ActivityID, order.MemberCode, order.ID, amount)
		} else {
			newOrderStatus = int(types.OrderStatusExpired)
			err = repository.IncrPromoExpiredTx(ctx, tx, order.ActivityID, order.MemberCode, order.ID, amount)
		}
		if err != nil {
			return perr.Retryable(fmt.Errorf("更新订单统计失败: order_no=%s, activity_id=%d, member_code=%s, id=%d, amount=%d err=%v",
				order.OrderNo, order.ActivityID, order.MemberCode, order.ID, amount, err))
		}

		n, err := tx.ActivityOrder.Update().
			Where(
				activityorder.ID(order.ID),
				activityorder.PayoutStatusEQ(int(types.PayoutStatusProcessing)),
			).
			SetStatus(newOrderStatus).
			SetPayoutStatus(int(types.PayoutStatusProcessed)).
			Save(ctx)
		if err != nil {
			return perr.Retryable(fmt.Errorf("更新订单状态失败: order_no=%s, activity_id=%d, member_code=%s, id=%d, amount=%d err=%v",
				order.OrderNo, order.ActivityID, order.MemberCode, order.ID, amount, err))
		}
		if n == 0 {
			logx.Debugf("[activity][payout] payout_status already processed order_no=%s", order.OrderNo)
		}
		return nil
	})
}

// 解析payload为 OrderPendingPayload
func parsePayload(payload types.Payload) (*types.OrderPendingPayload, error) {
	if payload.Name != topic.OperatorActivityOrderPending {
		return nil, perr.Permanent(errors.New("payload name is not OperatorActivityOrderPending"))
	}
	var orderPendingPayload types.OrderPendingPayload
	if err := payload.UnmarshalData(&orderPendingPayload); err != nil {
		return nil, perr.Permanent(fmt.Errorf("解析payload失败: payload=%v err=%v", payload, err))
	}

	return &orderPendingPayload, nil
}
