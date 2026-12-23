package kafka

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// ==================== 客户端配置测试 ====================

// TestNewClient 验证Kafka客户端配置
func TestNewClient(t *testing.T) {
	tests := []struct {
		name       string     // 测试场景
		brokers    []string   // Kafka Broker地址列表
		saslConfig SASLConfig // SASL认证配置
	}{
		{
			name: "empty brokers",
		},
		{
			name:    "invalid broker address",
			brokers: []string{""},
		},
		{
			name:    "missing sasl credentials",
			brokers: []string{"localhost:9092"},
			saslConfig: SASLConfig{
				Enabled:   true,
				Mechanism: "SCRAM-SHA-512",
			},
		},
		{
			name:    "unsupported sasl mechanism",
			brokers: []string{"localhost:9092"},
			saslConfig: SASLConfig{
				Enabled:   true,
				Mechanism: "UNKNOWN",
				Username:  "test",
				Password:  "test",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClient(tt.brokers, tt.saslConfig)
			if err == nil {
				client.Close()
				t.Fatal("expected kafka configuration error")
			}
		})
	}
}

// TestNewProducer 验证Kafka生产者配置
func TestNewProducer(t *testing.T) {
	c := Config{
		Brokers:            []string{"localhost:9092"}, // Kafka Broker地址列表
		Topic:              "p9-game-order-events",     // 游戏订单事件Topic
		ExpectedPartitions: 2,                          // Topic预期分区数
	}

	// 创建游戏订单事件生产者
	producer, err := NewProducer(c)
	if err != nil {
		t.Fatalf("create kafka producer: %v", err)
	}
	defer producer.Close()

	// 验证默认Topic
	if producer.OptValue(kgo.DefaultProduceTopic) != c.Topic {
		t.Fatal("unexpected kafka producer topic")
	}

	// 验证消息确认机制
	if producer.OptValue(kgo.RequiredAcks) != kgo.AllISRAcks() {
		t.Fatal("unexpected kafka producer acks")
	}

	// 验证幂等生产已启用
	if producer.OptValue(kgo.DisableIdempotentWrite) != false {
		t.Fatal("kafka idempotent write is disabled")
	}
}

// TestNewProducerInvalidConfig 验证非法 Topic 和预期分区数
func TestNewProducerInvalidConfig(t *testing.T) {
	tests := []struct {
		name       string // 测试场景
		topic      string // 事件主题
		partitions int    // 预期分区数
	}{
		{"empty topic", "", 2},
		{"invalid topic", "orders ", 2},
		{"zero partitions", "orders", 0},
		{"negative partitions", "orders", -1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			producer, err := NewProducer(Config{
				Brokers:            []string{"localhost:9092"}, // Kafka Broker地址列表
				Topic:              tt.topic,                   // 游戏订单事件Topic
				ExpectedPartitions: tt.partitions,              // Topic预期分区数
			})
			if err == nil {
				producer.Close()
				t.Fatal("expected producer configuration error")
			}
		})
	}
}

// ==================== Topic 启动校验测试 ====================

// testMetadataClient 记录元数据请求并模拟 Kafka 响应
type testMetadataClient struct {
	request  *kmsg.MetadataRequest  // 收到的请求
	response *kmsg.MetadataResponse // 模拟元数据
	err      error                  // 模拟请求错误
}

// Request 模拟 Kafka 元数据查询
func (c *testMetadataClient) Request(_ context.Context, req kmsg.Request) (kmsg.Response, error) {
	c.request, _ = req.(*kmsg.MetadataRequest)
	return c.response, c.err
}

// TestCheckTopicPartitions 验证分区数及各层元数据错误
func TestCheckTopicPartitions(t *testing.T) {
	c := Config{
		Topic:              "p9-game-order-events", // 游戏订单事件Topic
		ExpectedPartitions: 2,                      // Topic预期分区数
	}

	// 每个场景单独构造元数据
	metadata := func(count int) *kmsg.MetadataResponse {
		topic := kmsg.NewMetadataResponseTopic()
		topic.Topic = &c.Topic

		for i := range count {
			topic.Partitions = append(topic.Partitions, kmsg.MetadataResponseTopicPartition{
				Partition: int32(i), // 分区编号
			})
		}

		resp := kmsg.NewPtrMetadataResponse()
		resp.Topics = []kmsg.MetadataResponseTopic{topic}
		return resp
	}

	// Topic 不存在
	missing := metadata(0)
	missing.Topics[0].ErrorCode = kerr.UnknownTopicOrPartition.Code

	// 返回其他 Topic 的元数据
	other := metadata(2)
	other.Topics[0].Topic = kmsg.StringPtr("other")

	// 缺少 Topic 访问权限
	denied := metadata(0)
	denied.Topics[0].ErrorCode = kerr.TopicAuthorizationFailed.Code

	// Kafka 元数据响应异常
	failed := metadata(2)
	failed.ErrorCode = kerr.UnknownServerError.Code

	// 分区 Leader 不可用
	unavailable := metadata(2)
	unavailable.Topics[0].Partitions[1].ErrorCode = kerr.LeaderNotAvailable.Code

	tests := []struct {
		name       string                 // 测试场景
		response   *kmsg.MetadataResponse // 模拟元数据
		requestErr error                  // 请求错误
		wantErr    error                  // 预期保留的原始错误
		wantText   string                 // 预期错误信息片段
	}{
		{name: "matching partitions", response: metadata(2)},
		{name: "too few partitions", response: metadata(1), wantText: "expected 2, got 1"},
		{name: "too many partitions", response: metadata(3), wantText: "expected 2, got 3"},
		{name: "unknown topic", response: missing, wantErr: kerr.UnknownTopicOrPartition},
		{name: "request timeout", requestErr: context.DeadlineExceeded, wantErr: context.DeadlineExceeded},
		{name: "empty response", wantText: "empty metadata response"},
		{name: "no topics", response: kmsg.NewPtrMetadataResponse(), wantText: "got 0 topics"},
		{name: "wrong topic", response: other, wantText: "missing metadata"},
		{name: "metadata error", response: failed, wantErr: kerr.UnknownServerError},
		{name: "topic denied", response: denied, wantErr: kerr.TopicAuthorizationFailed},
		{name: "partition error", response: unavailable, wantErr: kerr.LeaderNotAvailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &testMetadataClient{
				response: tt.response,   // 模拟元数据
				err:      tt.requestErr, // 模拟请求错误
			}

			err := CheckTopicPartitions(t.Context(), client, c)

			// 只查询订单事件 Topic 且禁止自动创建
			req := client.request
			if req == nil || req.AllowAutoTopicCreation || len(req.Topics) != 1 {
				t.Fatalf("unexpected metadata request: %+v", req)
			}

			if name := req.Topics[0].Topic; name == nil || *name != c.Topic {
				t.Fatal("unexpected metadata topic")
			}

			// 校验成功场景
			if tt.wantErr == nil && tt.wantText == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}

			// 校验错误信息中包含目标 Topic
			if err == nil || !strings.Contains(err.Error(), c.Topic) {
				t.Fatalf("expected error with topic name, got %v", err)
			}

			// 校验原始错误是否保留
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("expected %v, got %v", tt.wantErr, err)
			}

			// 校验具体错误信息
			if tt.wantText != "" && !strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("expected %q in %v", tt.wantText, err)
			}
		})
	}
}
