package kafka

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/event"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"
)

// 确保实际 Kafka 客户端满足发布接口
var _ syncProducer = (*kgo.Client)(nil)

// ==================== 模拟生产者 ====================

// testProducer 模拟 Kafka 确认结果
type testProducer struct {
	records []*kgo.Record // 收到的全部消息
	err     error         // 模拟发送错误
}

// ProduceSync 记录发送的消息并返回模拟结果
func (p *testProducer) ProduceSync(_ context.Context, records ...*kgo.Record) kgo.ProduceResults {
	p.records = append(p.records, records...)

	// 模拟 Kafka 返回的消息位置
	r := records[0]
	r.Topic = "orders"
	r.Partition = 3
	r.Offset = 42

	return kgo.ProduceResults{
		{
			Record: r,     // 发送的消息
			Err:    p.err, // 模拟发送结果
		},
	}
}

// ==================== 事件发布测试 ====================

// TestPublishOrderEvent 验证发送内容和 Kafka 确认位置
func TestPublishOrderEvent(t *testing.T) {
	producer := &testProducer{}
	publisher := NewPublisher(producer)

	e := newPublishEvent()

	// 发布订单事件
	pos, err := publisher.Publish(t.Context(), e)
	if err != nil {
		t.Fatal(err)
	}

	// 每次调用只允许发布一条消息
	if len(producer.records) != 1 {
		t.Fatalf("unexpected record count %d", len(producer.records))
	}

	// 验证 Kafka 返回的消息位置
	want := RecordPosition{
		Topic:     "orders", // 事件主题
		Partition: 3,        // 所在分区
		Offset:    42,       // 分区内偏移量
	}

	if pos != want {
		t.Fatalf("unexpected position %+v", pos)
	}

	// 使用 Consumer 相同的解码逻辑验证消息内容
	r := producer.records[0]

	got, err := event.DecodeRecord(r.Key, r.Value)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, e) {
		t.Fatal("published event mismatch")
	}
}

// TestPublishBeforeSend 验证无效事件和发送前取消均不会调用 Producer
func TestPublishBeforeSend(t *testing.T) {
	producer := &testProducer{}
	publisher := NewPublisher(producer)

	// 非法事件必须在发送前拦截
	_, err := publisher.Publish(t.Context(), event.OrderEvent{})
	if err == nil || errors.Is(err, ErrPublishUnknown) {
		t.Fatalf("unexpected validation result: %v", err)
	}

	// 发送前上下文已经取消
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = publisher.Publish(ctx, newPublishEvent())
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrPublishUnknown) {
		t.Fatalf("unexpected cancellation result: %v", err)
	}

	// 两种情况均不允许调用 Producer
	if len(producer.records) != 0 {
		t.Fatal("producer called before validation or after cancellation")
	}
}

// TestPublishUnknown 验证提交未知时保留原始错误且不主动重发
func TestPublishUnknown(t *testing.T) {
	producer := &testProducer{
		err: context.DeadlineExceeded, // 模拟发布超时
	}

	publisher := NewPublisher(producer)

	// 模拟 Kafka 提交结果未知
	pos, err := publisher.Publish(t.Context(), newPublishEvent())

	// 同时保留提交未知标识和原始错误
	if !errors.Is(err, ErrPublishUnknown) || !errors.Is(err, producer.err) {
		t.Fatalf("unexpected publish error: %v", err)
	}

	// 未确认成功时不能返回有效消息位置
	if pos != (RecordPosition{}) {
		t.Fatalf("unexpected position %+v", pos)
	}

	// 发布失败后不能由 Publisher 主动重发
	if len(producer.records) != 1 {
		t.Fatalf("unexpected record count %d", len(producer.records))
	}
}

// ==================== 测试辅助函数 ====================

// newPublishEvent 构造一次合法的结算回滚事件
func newPublishEvent() event.OrderEvent {
	return event.OrderEvent{
		SchemaVersion: event.CurrentSchemaVersion, // 事件协议版本
		OperatorCode:  "OP01",                     // 所属厅业务编码
		OrderNo:       "100001",                   // P9 内部订单号
		OccurredAt:    1700000000000,              // 事件产生时间
		RequestID:     uuid.New(),                 // 本次 RPC 请求 ID

		// 结算回滚
		OperationType: operationpb.OrderOperationType_ORDER_OPERATION_TYPE_ROLLBACK_SETTLEMENT,

		// 结算回滚后恢复待结算状态
		Change: &event.OrderChange{
			Version: 3,                                                   // 订单状态版本号
			Status:  orderpb.OrderStatus_ORDER_STATUS_PENDING_SETTLEMENT, // 当前订单状态
		},
	}
}
