package svc

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"testing"

	"ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"

	"oa.98ent.com/p9/operator-game-order/ent"
	"oa.98ent.com/p9/operator-game-order/ent/membergameorder"
	checkpoint "oa.98ent.com/p9/operator-game-order/ent/membergameordercheckpoint"
	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
)

// ==================== Kafka 模拟客户端 ====================

// testOffsetClient 模拟 Kafka 分区位置和 Topic 元数据查询
type testOffsetClient struct {
	topic        kafkaclient.TopicMetadata // Topic 元数据
	start        []int64                   // 各分区最早可读取位置
	end          []int64                   // 各分区结束位置
	partitionID  []int32                   // 自定义响应分区编号
	partitionErr int16                     // 分区级错误码
	requestErr   error                     // 请求错误
	requests     int                       // 请求次数
}

// Request 模拟 Kafka 请求
func (c *testOffsetClient) Request(_ context.Context, req kmsg.Request) (kmsg.Response, error) {
	// 记录 Kafka 请求次数
	c.requests++

	// 模拟 Kafka 请求失败
	if c.requestErr != nil {
		return nil, c.requestErr
	}

	// 根据请求类型构造对应的模拟响应
	switch request := req.(type) {
	case *kmsg.ListOffsetsRequest:
		// 校验请求中的 Topic
		if len(request.Topics) != 1 || request.Topics[0].Topic != c.topic.Name {
			return nil, fmt.Errorf("unexpected offset topic")
		}

		// 校验请求中的分区数量
		partitions := request.Topics[0].Partitions
		if len(partitions) != c.topic.PartitionCount {
			return nil, fmt.Errorf("unexpected partition count")
		}

		// 根据查询时间戳选择对应的 Offset
		var offsets []int64

		switch partitions[0].Timestamp {
		case -2:
			offsets = c.start // 最早可读取位置
		case -1:
			offsets = c.end // 分区结束位置
		default:
			return nil, fmt.Errorf("unexpected offset timestamp")
		}

		// 构造 Topic 的 Offset 响应
		topic := kmsg.NewListOffsetsResponseTopic()
		topic.Topic = c.topic.Name

		// 构造各分区的 Offset 响应
		for i, offset := range offsets {
			partition := kmsg.NewListOffsetsResponseTopicPartition()
			partition.Partition = int32(i)       // 分区编号
			partition.Offset = offset            // 分区 Offset
			partition.ErrorCode = c.partitionErr // 分区级错误码

			// 使用自定义分区编号模拟异常响应
			if c.partitionID != nil {
				partition.Partition = c.partitionID[i]
			}

			topic.Partitions = append(topic.Partitions, partition)
		}

		// 返回 Offset 查询响应
		resp := kmsg.NewPtrListOffsetsResponse()
		resp.Topics = []kmsg.ListOffsetsResponseTopic{topic}

		return resp, nil

	case *kmsg.MetadataRequest:
		// 构造 Topic 元数据响应
		topic := kmsg.NewMetadataResponseTopic()
		topic.Topic = &c.topic.Name // Topic 名称
		topic.TopicID = c.topic.ID  // Topic 唯一标识

		// 构造全部分区的元数据
		for partitionID := range c.topic.PartitionCount {
			topic.Partitions = append(topic.Partitions, kmsg.MetadataResponseTopicPartition{
				Partition: int32(partitionID), // 分区编号
			})
		}

		// 返回 Topic 元数据查询响应
		resp := kmsg.NewPtrMetadataResponse()
		resp.Topics = []kmsg.MetadataResponseTopic{topic}

		return resp, nil

	default:
		return nil, fmt.Errorf("unexpected Kafka request %T", req)
	}
}

// ==================== 首次初始化条件测试 ====================

// TestPrepareCheckpoints 验证首次部署和正常重启的处理边界
func TestPrepareCheckpoints(t *testing.T) {
	topic := kafkaclient.TopicMetadata{
		Name:           "p9-game-order-events", // Topic 名称
		ID:             uuid.New(),             // Topic 唯一标识
		PartitionCount: 2,                      // Topic 分区数
	}

	tests := []struct {
		name            string  // 测试场景
		orderTable      bool    // 订单表是否存在
		checkpointTable bool    // 消费进度表是否存在
		start           []int64 // 最早可读取位置
		end             []int64 // 分区结束位置
		wantInitialize  bool    // 是否需要初始化
		wantErr         bool    // 是否预期返回错误
	}{
		{
			name:           "first deployment",
			start:          []int64{0, 0},
			end:            []int64{0, 0},
			wantInitialize: true,
		},
		{
			name:            "normal restart",
			orderTable:      true,
			checkpointTable: true,
		},
		{
			name:       "missing checkpoint table",
			orderTable: true,
			wantErr:    true,
		},
		{
			name:            "missing order table",
			checkpointTable: true,
			wantErr:         true,
		},
		{
			name:    "existing Kafka messages",
			start:   []int64{0, 0},
			end:     []int64{0, 10},
			wantErr: true,
		},
		{
			name:    "expired Kafka history",
			start:   []int64{5, 0},
			end:     []int64{5, 0},
			wantErr: true,
		},
		{
			name:    "invalid offset range",
			start:   []int64{10, 0},
			end:     []int64{5, 0},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			current := &schema.Schema{}

			if tt.orderTable {
				current.Tables = append(current.Tables, &schema.Table{
					Name: membergameorder.Table, // 订单表
				})
			}

			if tt.checkpointTable {
				current.Tables = append(current.Tables, &schema.Table{
					Name: checkpoint.Table, // 消费进度表
				})
			}

			client := &testOffsetClient{
				topic: topic,    // Topic 元数据
				start: tt.start, // 最早可读取位置
				end:   tt.end,   // 分区结束位置
			}

			initialize, err := prepareCheckpoints(t.Context(), current, client, topic)

			if (err != nil) != tt.wantErr {
				t.Fatalf("expected error=%t, got %v", tt.wantErr, err)
			}

			if initialize != tt.wantInitialize {
				t.Fatalf("expected initialize=%t, got %t", tt.wantInitialize, initialize)
			}

			// 已有任意一张表时禁止按首次部署查询 Offset
			if (tt.orderTable || tt.checkpointTable) && client.requests != 0 {
				t.Fatalf("unexpected Kafka requests: %d", client.requests)
			}
		})
	}
}

// TestPrepareCheckpointsKafkaErrors 验证 Kafka 异常时禁止初始化
func TestPrepareCheckpointsKafkaErrors(t *testing.T) {
	topic := kafkaclient.TopicMetadata{
		Name:           "p9-game-order-events", // Topic 名称
		ID:             uuid.New(),             // Topic 唯一标识
		PartitionCount: 2,                      // Topic 分区数
	}

	tests := []struct {
		name   string                  // 测试场景
		change func(*testOffsetClient) // 调整模拟响应
		want   string                  // 预期错误信息片段
	}{
		{
			name: "request timeout",
			change: func(c *testOffsetClient) {
				c.requestErr = context.DeadlineExceeded
			},
			want: "context deadline exceeded",
		},
		{
			name: "partition error",
			change: func(c *testOffsetClient) {
				c.partitionErr = kerr.LeaderNotAvailable.Code
			},
			want: "partition 0",
		},
		{
			name: "missing partition",
			change: func(c *testOffsetClient) {
				c.start = []int64{0}
			},
			want: "partition count mismatch",
		},
		{
			name: "duplicate partition",
			change: func(c *testOffsetClient) {
				c.partitionID = []int32{0, 0}
			},
			want: "duplicate partition ID",
		},
		{
			name: "invalid partition",
			change: func(c *testOffsetClient) {
				c.partitionID = []int32{-1, 1}
			},
			want: "invalid partition ID",
		},
		{
			name: "negative offset",
			change: func(c *testOffsetClient) {
				c.end = []int64{0, -1}
			},
			want: "invalid offset",
		},
		{
			name: "recreated topic",
			change: func(c *testOffsetClient) {
				c.topic.ID = uuid.New()
			},
			want: "ID changed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &testOffsetClient{
				topic: topic,         // Topic 元数据
				start: []int64{0, 0}, // 最早可读取位置
				end:   []int64{0, 0}, // 分区结束位置
			}

			tt.change(client)

			initialize, err := prepareCheckpoints(t.Context(), &schema.Schema{}, client, topic)

			if initialize || err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q, got initialize=%t, err=%v", tt.want, initialize, err)
			}
		})
	}
}

// ==================== 已有消费进度测试 ====================

// TestValidateCheckpoints 验证重启时的消费进度完整性
func TestValidateCheckpoints(t *testing.T) {
	topic := kafkaclient.TopicMetadata{
		Name:           "p9-game-order-events", // Topic 名称
		ID:             uuid.New(),             // Topic 唯一标识
		PartitionCount: 2,                      // Topic 分区数
	}

	// 构造已消费部分消息的进度记录
	records := func() []*ent.MemberGameOrderCheckpoint {
		return []*ent.MemberGameOrderCheckpoint{
			{
				Topic:      topic.Name, // Topic 名称
				TopicID:    topic.ID,   // Topic 唯一标识
				Partition:  0,          // 分区编号
				NextOffset: 100,        // 下次消费的起始 Offset
			},
			{
				Topic:      topic.Name, // Topic 名称
				TopicID:    topic.ID,   // Topic 唯一标识
				Partition:  1,          // 分区编号
				NextOffset: 200,        // 下次消费的起始 Offset
			},
		}
	}

	// 正常重启必须保留已提交的进度
	valid := records()

	if err := validateCheckpoints(topic, valid); err != nil {
		t.Fatal(err)
	}

	if valid[0].NextOffset != 100 || valid[1].NextOffset != 200 {
		t.Fatal("checkpoint offsets were modified")
	}

	// 缺失消费进度
	if err := validateCheckpoints(topic, nil); err == nil {
		t.Fatal("expected empty checkpoints error")
	}

	if err := validateCheckpoints(topic, records()[:1]); err == nil {
		t.Fatal("expected missing checkpoint error")
	}

	tests := []struct {
		name   string                               // 测试场景
		change func(*ent.MemberGameOrderCheckpoint) // 调整消费进度
	}{
		{
			name: "wrong topic",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.Topic = "other-topic"
			},
		},
		{
			name: "recreated topic",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.TopicID = uuid.New()
			},
		},
		{
			name: "duplicate partition",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.Partition = 0
			},
		},
		{
			name: "unexpected partition",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.Partition = 2
			},
		},
		{
			name: "negative offset",
			change: func(record *ent.MemberGameOrderCheckpoint) {
				record.NextOffset = -1
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := records()
			tt.change(data[1])

			if err := validateCheckpoints(topic, data); err == nil {
				t.Fatal("expected checkpoint validation error")
			}
		})
	}
}

// ==================== 消费进度初始化测试 ====================

// testMigrationConn 模拟 Ent 迁移事务连接
type testMigrationConn struct {
	dialect.ExecQuerier

	query    string // 执行的 SQL
	args     []any  // SQL 参数
	affected int64  // 实际插入行数
	err      error  // 模拟执行错误
}

// Exec 记录批量插入语句及参数
func (c *testMigrationConn) Exec(_ context.Context, query string, args, result any) error {
	c.query = query
	c.args = args.([]any)

	if c.err != nil {
		return c.err
	}

	*(result.(*entsql.Result)) = driver.RowsAffected(c.affected)

	return nil
}

// TestInsertCheckpoints 验证首次批量初始化及错误传递
func TestInsertCheckpoints(t *testing.T) {
	topic := kafkaclient.TopicMetadata{
		Name:           "p9-game-order-events", // Topic 名称
		ID:             uuid.New(),             // Topic 唯一标识
		PartitionCount: 2,                      // Topic 分区数
	}

	// 正常批量插入
	conn := &testMigrationConn{
		affected: 2, // 成功插入两个分区
	}

	if err := insertCheckpoints(t.Context(), conn, topic); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(conn.query, checkpoint.Table) {
		t.Fatalf("unexpected insert query: %s", conn.query)
	}

	// 每个分区包含 6 个写入字段
	if len(conn.args) != 12 {
		t.Fatalf("expected 12 arguments, got %d", len(conn.args))
	}

	for partitionID := range topic.PartitionCount {
		index := partitionID * 6

		if conn.args[index+2] != topic.Name || conn.args[index+3] != topic.ID {
			t.Fatalf("unexpected topic metadata for partition %d", partitionID)
		}

		if conn.args[index+4] != int32(partitionID) || conn.args[index+5] != int64(0) {
			t.Fatalf("unexpected checkpoint for partition %d", partitionID)
		}
	}

	// 实际插入数量不足
	conn.affected = 1

	if err := insertCheckpoints(t.Context(), conn, topic); err == nil {
		t.Fatal("expected inserted checkpoint count mismatch")
	}

	// 数据库插入失败必须保留原始错误
	insertErr := errors.New("insert failed")
	conn.err = insertErr

	if err := insertCheckpoints(t.Context(), conn, topic); !errors.Is(err, insertErr) {
		t.Fatalf("expected insert error, got %v", err)
	}
}
