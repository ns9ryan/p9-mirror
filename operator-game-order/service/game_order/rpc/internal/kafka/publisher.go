package kafka

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/event"
)

// publishTimeout 单次发布的上下文时限, 在途消息仍可能继续等待确认
const publishTimeout = 5 * time.Second

// ErrPublishUnknown 表示无法确认订单事件是否已写入 Kafka
var ErrPublishUnknown = errors.New("kafka: order event publish result unknown")

// syncProducer 仅保留发布订单事件所需的同步发送能力
type syncProducer interface {
	ProduceSync(context.Context, ...*kgo.Record) kgo.ProduceResults
}

// Publisher 使用共享 Producer 发布订单事件
type Publisher struct {
	producer syncProducer // 由 ServiceContext 统一管理
}

// RecordPosition 保存 Kafka 确认后的消息位置
type RecordPosition struct {
	Topic     string // 事件主题
	Partition int32  // 所在分区
	Offset    int64  // 分区内偏移量
}

// NewPublisher 创建订单事件发布器
func NewPublisher(producer syncProducer) *Publisher {
	return &Publisher{
		producer: producer, // 共享 Kafka 生产者
	}
}

// Publish 同步发布一项订单变更, 开始发送后独立等待 Kafka 确认
func (p *Publisher) Publish(ctx context.Context, e event.OrderEvent) (RecordPosition, error) {
	// 校验事件并生成 Kafka 消息
	key, value, err := event.EncodeRecord(e)
	if err != nil {
		return RecordPosition{}, fmt.Errorf("kafka: encode order event: %w", err)
	}

	// 沿用共享 Producer 的默认 Topic 和分区器
	record := &kgo.Record{
		Key:   key,   // 同一订单使用固定 Key
		Value: value, // 成功变更事件
	}

	// 发送前已取消, 可以确定本次事件尚未提交
	if err := ctx.Err(); err != nil {
		return RecordPosition{}, err
	}

	// 保留链路信息, 单独控制本次发布的等待时间
	publishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()

	// 以 Producer 返回的结果为准, 超时后仍可能收到成功确认
	ack, err := p.producer.ProduceSync(publishCtx, record).First()
	if err != nil {
		// 无法排除事件已写入时禁止业务层盲目重发
		return RecordPosition{}, fmt.Errorf("%w: %w", ErrPublishUnknown, err)
	}

	// 返回实际写入位置用于日志追踪及问题排查
	return RecordPosition{
		Topic:     ack.Topic,     // 事件主题
		Partition: ack.Partition, // 所在分区
		Offset:    ack.Offset,    // 分区内偏移量
	}, nil
}
