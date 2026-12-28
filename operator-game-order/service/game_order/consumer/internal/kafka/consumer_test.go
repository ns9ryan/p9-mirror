package kafka

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/ent"
	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
)

// ==================== Consumer 客户端测试 ====================

// TestNewClient 验证固定分区 Consumer 的客户端配置
func TestNewClient(t *testing.T) {
	c := kafkaclient.Config{
		Brokers:            []string{"localhost:9092"}, // Kafka Broker 地址列表
		Topic:              "p9-game-order-events",     // 订单事件 Topic
		ExpectedPartitions: 2,                          // Topic 预期分区数
	}

	client, err := newClient(c, "game-order-consumer")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	// 验证 Consumer 客户端标识
	if client.OptValue(kgo.ClientID) != "game-order-consumer" {
		t.Fatal("unexpected client ID")
	}

	// 首版不使用 Consumer Group
	if client.OptValue(kgo.ConsumerGroup) != "" {
		t.Fatal("unexpected consumer group")
	}

	// Offset 越界时禁止自动重置
	if client.OptValue(kgo.ConsumeResetOffset) != kgo.NoResetOffset() {
		t.Fatal("unexpected reset offset")
	}

	// 当前阶段禁止后台预取消息
	if client.OptValue(kgo.MaxConcurrentFetches) != 0 {
		t.Fatal("unexpected max concurrent fetches")
	}

	// 完成消费进度校验之前不订阅任何 Topic
	if topics := client.GetConsumeTopics(); len(topics) != 0 {
		t.Fatalf("unexpected consume topics: %v", topics)
	}
}

// TestNewConsumerCanceled 验证启动上下文取消时不创建 Consumer
func TestNewConsumerCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	client, err := NewConsumer(ctx, kafkaclient.Config{}, "game-order-consumer", nil)

	if client != nil {
		client.Close()
		t.Fatal("unexpected Kafka client")
	}

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context canceled, got %v", err)
	}
}

// ==================== 消费进度恢复测试 ====================

// TestBuildPartitionOffsets 验证各分区从已保存的消费进度恢复
func TestBuildPartitionOffsets(t *testing.T) {
	topic := kafkaclient.TopicMetadata{
		Name:           "p9-game-order-events", // Topic 名称
		ID:             uuid.New(),             // Topic 唯一标识
		PartitionCount: 2,                      // Topic 分区数
	}

	tests := []struct {
		name    string   // 测试场景
		start   [2]int64 // 各分区最早可读取位置
		end     [2]int64 // 各分区结束位置
		next    [2]int64 // 各分区下次消费位置
		reverse bool     // 是否颠倒数据库记录顺序
	}{
		{
			name:  "first startup",
			start: [2]int64{0, 0},
			end:   [2]int64{0, 0},
			next:  [2]int64{0, 0},
		},
		{
			name:  "RPC published before consumer startup",
			start: [2]int64{0, 0},
			end:   [2]int64{100, 200},
			next:  [2]int64{0, 0},
		},
		{
			name:  "normal restart",
			start: [2]int64{0, 0},
			end:   [2]int64{1500, 2000},
			next:  [2]int64{1000, 1800},
		},
		{
			name:  "next offset equals log start offset",
			start: [2]int64{100, 200},
			end:   [2]int64{500, 600},
			next:  [2]int64{100, 200},
		},
		{
			name:  "next offset equals high watermark",
			start: [2]int64{100, 200},
			end:   [2]int64{500, 600},
			next:  [2]int64{500, 600},
		},
		{
			name:  "retained history with valid checkpoints",
			start: [2]int64{100, 200},
			end:   [2]int64{500, 600},
			next:  [2]int64{300, 400},
		},
		{
			name:    "unordered checkpoints",
			start:   [2]int64{0, 0},
			end:     [2]int64{500, 600},
			next:    [2]int64{123, 456},
			reverse: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := make([]*ent.MemberGameOrderCheckpoint, topic.PartitionCount)
			offsets := make([]kafkaclient.PartitionOffsets, topic.PartitionCount)

			// 构造 PostgreSQL 消费进度和 Kafka 分区位置
			for partitionID := range topic.PartitionCount {
				records[partitionID] = &ent.MemberGameOrderCheckpoint{
					Topic:      topic.Name,           // Topic 名称
					TopicID:    topic.ID,             // Topic 唯一标识
					Partition:  int32(partitionID),   // 分区编号
					NextOffset: tt.next[partitionID], // 下次消费的起始 Offset
				}

				offsets[partitionID] = kafkaclient.PartitionOffsets{
					LogStartOffset: tt.start[partitionID], // 最早可读取的 Offset
					HighWatermark:  tt.end[partitionID],   // 分区结束位置
				}
			}

			// 数据库记录顺序不影响分区恢复位置
			if tt.reverse {
				records[0], records[1] = records[1], records[0]
			}

			partitions, err := buildPartitionOffsets(topic, records, offsets)
			if err != nil {
				t.Fatal(err)
			}

			if len(partitions) != topic.PartitionCount {
				t.Fatalf("expected %d partitions, got %d", topic.PartitionCount, len(partitions))
			}

			// 每个分区必须准确恢复到自己的 next_offset
			for partitionID, expected := range tt.next {
				offset, exists := partitions[int32(partitionID)]
				if !exists {
					t.Fatalf("missing partition %d", partitionID)
				}

				if offset != kgo.NewOffset().At(expected) {
					t.Fatalf("partition %d expected offset %d, got %v", partitionID, expected, offset)
				}
			}

			// 恢复过程不能修改原有消费进度
			for _, record := range records {
				if record.NextOffset != tt.next[record.Partition] {
					t.Fatalf("checkpoint modified for partition %d", record.Partition)
				}
			}
		})
	}
}

// TestBuildPartitionOffsetsInvalid 验证异常消费进度禁止恢复订阅
func TestBuildPartitionOffsetsInvalid(t *testing.T) {
	topic := kafkaclient.TopicMetadata{
		Name:           "p9-game-order-events", // Topic 名称
		ID:             uuid.New(),             // Topic 唯一标识
		PartitionCount: 2,                      // Topic 分区数
	}

	// 模拟两个分区当前可读取的 Offset 范围
	offsets := []kafkaclient.PartitionOffsets{
		{LogStartOffset: 10, HighWatermark: 100},
		{LogStartOffset: 20, HighWatermark: 200},
	}

	// 每个测试场景独立构造消费进度
	records := func() []*ent.MemberGameOrderCheckpoint {
		return []*ent.MemberGameOrderCheckpoint{
			{
				Topic:      topic.Name, // Topic 名称
				TopicID:    topic.ID,   // Topic 唯一标识
				Partition:  0,          // 分区编号
				NextOffset: 50,         // 下次消费的起始 Offset
			},
			{
				Topic:      topic.Name, // Topic 名称
				TopicID:    topic.ID,   // Topic 唯一标识
				Partition:  1,          // 分区编号
				NextOffset: 100,        // 下次消费的起始 Offset
			},
		}
	}

	tests := []struct {
		name   string                               // 测试场景
		change func(*ent.MemberGameOrderCheckpoint) // 调整消费进度
		want   string                               // 预期错误信息片段
	}{
		{
			name: "wrong topic",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.Topic = "other-topic"
			},
			want: "topic mismatch",
		},
		{
			name: "recreated topic",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.TopicID = uuid.New()
			},
			want: "topic ID mismatch",
		},
		{
			name: "negative partition ID",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.Partition = -1
			},
			want: "invalid partition ID",
		},
		{
			name: "unexpected partition ID",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.Partition = 2
			},
			want: "invalid partition ID",
		},
		{
			name: "duplicate partition ID",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.Partition = 0
			},
			want: "duplicate partition ID",
		},
		{
			name: "negative next offset",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.NextOffset = -1
			},
			want: "offset out of range",
		},
		{
			name: "next offset below log start offset",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.NextOffset = 19
			},
			want: "offset out of range",
		},
		{
			name: "next offset above high watermark",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.NextOffset = 201
			},
			want: "offset out of range",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := records()
			tt.change(data[1])

			partitions, err := buildPartitionOffsets(topic, data, offsets)

			// 任意一个分区异常时禁止返回部分订阅结果
			if partitions != nil {
				t.Fatalf("unexpected partial partitions: %v", partitions)
			}

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
		})
	}

	t.Run("empty checkpoints", func(t *testing.T) {
		partitions, err := buildPartitionOffsets(topic, nil, offsets)

		if partitions != nil || err == nil {
			t.Fatal("expected empty checkpoints error")
		}
	})

	t.Run("missing checkpoint", func(t *testing.T) {
		partitions, err := buildPartitionOffsets(topic, records()[:1], offsets)

		if partitions != nil || err == nil {
			t.Fatal("expected missing checkpoint error")
		}
	})

	t.Run("missing Kafka partition offsets", func(t *testing.T) {
		partitions, err := buildPartitionOffsets(topic, records(), offsets[:1])

		if partitions != nil || err == nil {
			t.Fatal("expected missing partition offsets error")
		}
	})

	t.Run("increased Kafka partitions", func(t *testing.T) {
		expanded := topic
		expanded.PartitionCount = 3

		expandedOffsets := []kafkaclient.PartitionOffsets{
			{LogStartOffset: 10, HighWatermark: 100},
			{LogStartOffset: 20, HighWatermark: 200},
			{LogStartOffset: 0, HighWatermark: 0},
		}

		partitions, err := buildPartitionOffsets(expanded, records(), expandedOffsets)

		if partitions != nil || err == nil {
			t.Fatal("expected increased partition count error")
		}
	})
}
