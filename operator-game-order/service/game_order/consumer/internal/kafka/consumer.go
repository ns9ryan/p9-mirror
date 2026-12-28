package kafka

import (
	"context"
	"fmt"

	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/ent"
	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
)

// NewConsumer 创建订单事件 Consumer 并从 PostgreSQL 消费进度恢复订阅
func NewConsumer(ctx context.Context, c kafkaclient.Config, clientID string, records []*ent.MemberGameOrderCheckpoint) (*kgo.Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// 创建 Kafka 客户端
	client, err := newClient(c, clientID)
	if err != nil {
		return nil, err
	}

	// 校验全部分区的消费进度并恢复订阅
	if err := subscribePartitions(ctx, client, c, records); err != nil {
		client.Close()
		return nil, err
	}

	return client, nil
}

// newClient 创建使用固定分区订阅的 Kafka 客户端
func newClient(c kafkaclient.Config, clientID string) (*kgo.Client, error) {
	return kafkaclient.NewClient(
		c,                      // Kafka 公共配置
		kgo.ClientID(clientID), // Consumer 客户端标识
		kgo.ConsumeResetOffset(kgo.NoResetOffset()), // 禁止 Offset 越界时自动重置
		kgo.MaxConcurrentFetches(0),                 // 暂时仅在主动 Poll 时拉取消息
	)
}

// subscribePartitions 核对 Topic 元数据并固定订阅全部分区
func subscribePartitions(ctx context.Context, client *kgo.Client, c kafkaclient.Config, records []*ent.MemberGameOrderCheckpoint) error {
	// 获取并校验订单事件 Topic 元数据
	topic, err := kafkaclient.LoadTopicMetadata(ctx, client, c)
	if err != nil {
		return fmt.Errorf("load game order Kafka topic: %w", err)
	}

	// 获取全部分区当前可读取的 Offset 范围
	offsets, err := kafkaclient.LoadPartitionOffsets(ctx, client, topic)
	if err != nil {
		return fmt.Errorf("load game order partition offsets: %w", err)
	}

	// 所有分区校验通过后才能恢复订阅
	partitions, err := buildPartitionOffsets(topic, records, offsets)
	if err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// 按照 PostgreSQL 保存的 next_offset 固定订阅全部分区
	client.AddConsumePartitions(map[string]map[int32]kgo.Offset{
		topic.Name: partitions, // 订单事件 Topic 及各分区起始位置
	})

	return nil
}

// buildPartitionOffsets 校验消费进度并构造各分区的 Kafka 起始位置
func buildPartitionOffsets(topic kafkaclient.TopicMetadata, records []*ent.MemberGameOrderCheckpoint, offsets []kafkaclient.PartitionOffsets) (map[int32]kgo.Offset, error) {
	// 消费进度必须完整覆盖当前 Topic 的全部分区
	if len(records) != topic.PartitionCount {
		return nil, fmt.Errorf(
			"game order checkpoint count mismatch for topic %q: expected %d, got %d",
			topic.Name,
			topic.PartitionCount,
			len(records),
		)
	}

	// Kafka 返回的 Offset 范围必须覆盖全部分区
	if len(offsets) != topic.PartitionCount {
		return nil, fmt.Errorf(
			"game order offset count mismatch for topic %q: expected %d, got %d",
			topic.Name,
			topic.PartitionCount,
			len(offsets),
		)
	}

	partitions := make(map[int32]kgo.Offset, topic.PartitionCount)

	for _, record := range records {
		// 核对 Topic 名称
		if record.Topic != topic.Name {
			return nil, fmt.Errorf(
				"game order checkpoint topic mismatch: expected %q, got %q",
				topic.Name,
				record.Topic,
			)
		}

		// 同名 Topic 重建后禁止沿用旧消费进度
		if record.TopicID != topic.ID {
			return nil, fmt.Errorf(
				"game order checkpoint topic ID mismatch for topic %q: expected %s, got %s",
				topic.Name,
				topic.ID,
				record.TopicID,
			)
		}

		partitionID := record.Partition

		// 校验分区编号范围
		if partitionID < 0 || int(partitionID) >= topic.PartitionCount {
			return nil, fmt.Errorf(
				"game order checkpoint invalid partition ID %d for topic %q",
				partitionID,
				topic.Name,
			)
		}

		// 同一分区只能保存一条消费进度
		if _, exists := partitions[partitionID]; exists {
			return nil, fmt.Errorf(
				"game order checkpoint duplicate partition ID %d for topic %q",
				partitionID,
				topic.Name,
			)
		}

		offset := offsets[partitionID]

		// 消费进度必须处于 Kafka 当前可读取范围内
		if record.NextOffset < offset.LogStartOffset || record.NextOffset > offset.HighWatermark {
			return nil, fmt.Errorf(
				"game order checkpoint offset out of range for topic %q partition %d: next=%d, start=%d, end=%d",
				topic.Name,
				partitionID,
				record.NextOffset,
				offset.LogStartOffset,
				offset.HighWatermark,
			)
		}

		// next_offset 已经表示下次读取位置, 无需再次加 1
		partitions[partitionID] = kgo.NewOffset().At(record.NextOffset)
	}

	return partitions, nil
}
