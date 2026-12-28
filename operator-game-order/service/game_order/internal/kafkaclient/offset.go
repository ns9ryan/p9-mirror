package kafkaclient

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Kafka ListOffsets 请求的特殊时间戳
const (
	earliestOffsetTimestamp int64 = -2 // 查询最早可读取位置
	latestOffsetTimestamp   int64 = -1 // 查询分区结束位置
)

// PartitionOffsets 保存 Kafka 分区的可读取 Offset 范围
type PartitionOffsets struct {
	LogStartOffset int64 // 最早可读取的 Offset
	HighWatermark  int64 // 已完成复制的消息结束位置
}

// LoadPartitionOffsets 获取全部分区的 Offset 范围, 返回切片下标对应分区编号
func LoadPartitionOffsets(ctx context.Context, client kmsg.Requestor, topic TopicMetadata) ([]PartitionOffsets, error) {
	if topic.Name == "" || topic.ID == uuid.Nil || topic.PartitionCount <= 0 {
		return nil, fmt.Errorf("kafka: invalid topic metadata")
	}

	// 查询各分区最早可读取的位置
	startOffsets, err := listOffsets(ctx, client, topic, earliestOffsetTimestamp)
	if err != nil {
		return nil, fmt.Errorf("kafka: load log start offsets: %w", err)
	}

	// 查询各分区已完成复制的消息结束位置
	endOffsets, err := listOffsets(ctx, client, topic, latestOffsetTimestamp)
	if err != nil {
		return nil, fmt.Errorf("kafka: load high watermarks: %w", err)
	}

	// ListOffsets 按 Topic 名称查询, 完成后再次核对 Topic 身份
	current, err := LoadTopicMetadata(ctx, client, Config{
		Topic:              topic.Name,           // 订单事件 Topic
		ExpectedPartitions: topic.PartitionCount, // Topic 预期分区数
	})
	if err != nil {
		return nil, err
	}

	if current.ID != topic.ID {
		return nil, fmt.Errorf("kafka: topic %q ID changed from %s to %s", topic.Name, topic.ID, current.ID)
	}

	// 汇总并校验各分区的 Offset 范围
	offsets := make([]PartitionOffsets, topic.PartitionCount)

	for partitionID := range offsets {
		if startOffsets[partitionID] > endOffsets[partitionID] {
			return nil, fmt.Errorf(
				"kafka: topic %q partition %d invalid offset range: start=%d, end=%d",
				topic.Name,
				partitionID,
				startOffsets[partitionID],
				endOffsets[partitionID],
			)
		}

		offsets[partitionID] = PartitionOffsets{
			LogStartOffset: startOffsets[partitionID], // 最早可读取的 Offset
			HighWatermark:  endOffsets[partitionID],   // 已完成复制的消息结束位置
		}
	}

	return offsets, nil
}

// listOffsets 批量查询指定 Topic 的全部分区位置
func listOffsets(ctx context.Context, client kmsg.Requestor, topic TopicMetadata, timestamp int64) ([]int64, error) {
	// 构造目标 Topic 的分区请求
	target := kmsg.NewListOffsetsRequestTopic()
	target.Topic = topic.Name
	target.Partitions = make([]kmsg.ListOffsetsRequestTopicPartition, topic.PartitionCount)

	for partitionID := range target.Partitions {
		partition := kmsg.NewListOffsetsRequestTopicPartition()
		partition.Partition = int32(partitionID)
		partition.Timestamp = timestamp

		target.Partitions[partitionID] = partition
	}

	// 使用普通消费者身份查询分区位置
	req := kmsg.NewPtrListOffsetsRequest()
	req.Topics = []kmsg.ListOffsetsRequestTopic{target}
	req.IsolationLevel = 0

	resp, err := req.RequestWith(ctx, client)
	if err != nil {
		return nil, fmt.Errorf("kafka: request offsets for topic %q: %w", topic.Name, err)
	}

	// 核对响应中的 Topic 和分区数量
	if resp == nil || len(resp.Topics) != 1 || resp.Topics[0].Topic != topic.Name {
		return nil, fmt.Errorf("kafka: invalid offset response for topic %q", topic.Name)
	}

	partitions := resp.Topics[0].Partitions
	if len(partitions) != topic.PartitionCount {
		return nil, fmt.Errorf(
			"kafka: topic %q offset partition count mismatch: expected %d, got %d",
			topic.Name,
			topic.PartitionCount,
			len(partitions),
		)
	}

	// Kafka 返回的分区顺序不固定
	offsets := make([]int64, topic.PartitionCount)
	partitionExists := make([]bool, topic.PartitionCount)

	for _, partition := range partitions {
		partitionID := partition.Partition

		// 检查分区级错误
		if err := kerr.ErrorForCode(partition.ErrorCode); err != nil {
			return nil, fmt.Errorf("kafka: topic %q partition %d: %w", topic.Name, partitionID, err)
		}

		// 校验分区编号及 Offset
		if partitionID < 0 || int(partitionID) >= topic.PartitionCount {
			return nil, fmt.Errorf("kafka: topic %q invalid partition ID %d", topic.Name, partitionID)
		}

		if partitionExists[partitionID] {
			return nil, fmt.Errorf("kafka: topic %q duplicate partition ID %d", topic.Name, partitionID)
		}

		if partition.Offset < 0 {
			return nil, fmt.Errorf("kafka: topic %q partition %d invalid offset %d", topic.Name, partitionID, partition.Offset)
		}

		partitionExists[partitionID] = true
		offsets[partitionID] = partition.Offset
	}

	return offsets, nil
}
