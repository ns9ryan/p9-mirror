package repository

import (
	"context"
	"encoding/json"
	"time"

	"oa.98ent.com/p9/common/xkafka/topic"

	"oa.98ent.com/p9/operator-activity/modules/activity/types"

	"oa.98ent.com/p9/common/xkafka"

	"github.com/zeromicro/go-zero/core/logx"
)

// KafkaPublisher 基于 xkafka 的消息发布
type KafkaPublisher struct {
	pusher *xkafka.Producer
}

// NewKafkaPublisher 创建发布器；brokers 为空时发布为 no-op（便于单测）。
// username/password 非空时使用 SCRAM-SHA-512；caFile 为空表示 SASL_PLAINTEXT（不启 TLS）。
func NewKafkaPublisher(brokers []string, username, password, caFile string) *KafkaPublisher {
	if len(brokers) == 0 {
		return nil
	}
	return &KafkaPublisher{
		pusher: xkafka.NewProducerFromConfig(xkafka.ProducerConfig{
			Brokers:                brokers,
			Username:               username,
			Password:               password,
			CaFile:                 caFile,
			AllowAutoTopicCreation: true,
			BatchTimeout:           10 * time.Millisecond,
		}),
	}
}

func (k *KafkaPublisher) Close() {
	if k.pusher != nil {
		k.pusher.Close()
	}
}

// PublishOrderCreated 发布活动奖励订单创建消息
func (k *KafkaPublisher) PublishOrderCreated(ctx context.Context, orders []*types.ActivityOrder) error {
	if k.pusher == nil {
		return nil
	}
	for _, order := range orders {
		// 业务数据payload
		ocp := &types.OrderCreatedPayload{
			OperatorCode: order.OperatorCode,
			ActivityID:   order.ActivityID,
			MemberID:     order.MemberID,
			MemberCode:   order.MemberCode,
			GlobalID:     order.GlobalID,
			AgentID:      order.AgentID,
			OrderNo:      order.OrderNo,
			OrderID:      order.ID,
			OrderStatus:  int(order.Status),
			Amount:       order.RewardsTotal,
			Timestamp:    order.CreatedAt.Unix(),
		}
		// 创建xkafka.Payload
		payload, err := xkafka.NewPayload(topic.OperatorActivityOrderCreated, ocp)
		if err != nil {
			return err
		}
		logx.Debugf("[activity][kafka] 发布订单创建消息 order_no=%s member_code=%s amount=%d",
			order.OrderNo, order.MemberCode, order.RewardsTotal)
		if err := k.pusher.PushPayload(ctx, topic.OperatorActivityOrderCreated, payload); err != nil {
			return err
		}
	}
	return nil
}

// PublishOrderPayout 发布活动奖励订单派发消息
func (k *KafkaPublisher) PublishOrderPending(ctx context.Context, order *types.ActivityOrder) error {
	if k.pusher == nil {
		return nil
	}
	// 业务数据payload
	opp := &types.OrderPendingPayload{
		OperatorCode: order.OperatorCode,
		ActivityID:   order.ActivityID,
		MemberID:     order.MemberID,
		MemberCode:   order.MemberCode,
		GlobalID:     order.GlobalID,
		AgentID:      order.AgentID,
		OrderNo:      order.OrderNo,
		OrderID:      order.ID,
		OrderStatus:  int(order.Status),
		Amount:       order.RewardsTotal,
		Timestamp:    order.CreatedAt.Unix(),
	}

	payload, err := xkafka.NewPayload(topic.OperatorActivityOrderPending, opp)
	if err != nil {
		return err
	}
	logx.Debugf("[activity][kafka] 发布待派发消息 order_no=%s member_code=%s amount=%d",
		order.OrderNo, order.MemberCode, order.RewardsTotal)
	return k.pusher.PushPayload(ctx, topic.OperatorActivityOrderPending, payload)
}

// PublishOrderPayout 发布活动奖励订单派发消息
func (k *KafkaPublisher) PublishOrderPayout(ctx context.Context, order *types.ActivityOrder) error {
	if k.pusher == nil {
		return nil
	}
	// 业务数据payload
	opp := &types.OrderPayoutPayload{
		OperatorCode: order.OperatorCode,
		ActivityID:   order.ActivityID,
		MemberID:     order.MemberID,
		MemberCode:   order.MemberCode,
		GlobalID:     order.GlobalID,
		AgentID:      order.AgentID,
		OrderNo:      order.OrderNo,
		OrderID:      order.ID,
		OrderStatus:  int(order.Status),
		Amount:       order.RewardsTotal,
		Timestamp:    order.CreatedAt.Unix(),
	}

	payload, err := xkafka.NewPayload(topic.OperatorActivityOrderPayout, opp)
	if err != nil {
		return err
	}
	logx.Debugf("[activity][kafka] 发布派发消息 order_no=%s member_code=%s amount=%d",
		order.OrderNo, order.MemberCode, order.RewardsTotal)
	return k.pusher.PushPayload(ctx, topic.OperatorActivityOrderPayout, payload)
}

// PublishDepositApproved 发布充值审核通过消息
func (k *KafkaPublisher) PublishDepositApproved(ctx context.Context, data *types.DepositPayload) error {
	if k.pusher == nil || data == nil {
		return nil
	}
	// 序列化业务数据
	dataRaw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	// 创建xkafka.Payload
	payload, err := xkafka.NewPayload(topic.GameUserDepositOrderApproved, dataRaw)
	if err != nil {
		return err
	}
	return k.pusher.PushPayload(ctx, topic.GameUserDepositOrderApproved, payload)
}

// PublishRegister 发布会员注册消息
func (k *KafkaPublisher) PublishRegister(ctx context.Context, data *types.RegisterPayload) error {
	if k.pusher == nil || data == nil {
		return nil
	}
	// 业务数据
	dataRaw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	// 创建xkafka.Payload
	payload, err := xkafka.NewPayload(topic.GameUserRegister, dataRaw)
	if err != nil {
		return err
	}
	return k.pusher.PushPayload(ctx, topic.GameUserRegister, payload)
}

// PublishBetSettled 发布投注结算消息
func (k *KafkaPublisher) PublishBetSettled(ctx context.Context, data *types.BetPayload) error {
	if k.pusher == nil || data == nil {
		return nil
	}
	// 业务数据
	dataRaw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	// 创建xkafka.Payload
	payload, err := xkafka.NewPayload(topic.GameUserGameOrderSettled, dataRaw)
	if err != nil {
		return err
	}
	return k.pusher.PushPayload(ctx, topic.GameUserGameOrderSettled, payload)
}

// PublishCheckInEvent 向消息中间件发布签到事件（由签到 RPC 写记录后调用，引擎消费建单派奖）
func (k *KafkaPublisher) PublishCheckInEvent(ctx context.Context, data *types.CheckInPayload) error {
	if k.pusher == nil || data == nil {
		return nil
	}
	payload, err := xkafka.NewPayload(topic.OperatorActivityCheckIn, data)
	if err != nil {
		return err
	}
	return k.pusher.PushPayload(ctx, topic.OperatorActivityCheckIn, payload)
}
