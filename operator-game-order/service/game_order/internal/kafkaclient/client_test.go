package kafkaclient

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl"
)

// ==================== 客户端配置测试 ====================

// TestNewClient 验证 Broker 地址和 SASL 配置
func TestNewClient(t *testing.T) {
	tests := []struct {
		name    string     // 测试场景
		brokers []string   // Broker 地址列表
		auth    SASLConfig // SASL 认证配置
		want    string     // 预期错误信息
	}{
		{
			name: "empty brokers",
			want: "empty brokers",
		},
		{
			name:    "invalid broker address",
			brokers: []string{""},
			want:    "invalid broker address",
		},
		{
			name:    "missing sasl credentials",
			brokers: []string{"localhost:9092"},
			auth: SASLConfig{
				Enabled:   true,
				Mechanism: "SCRAM-SHA-512",
			},
			want: "username and password are required",
		},
		{
			name:    "unsupported sasl mechanism",
			brokers: []string{"localhost:9092"},
			auth: SASLConfig{
				Enabled:   true,
				Mechanism: "UNKNOWN",
				Username:  "test",
				Password:  "test",
			},
			want: "unsupported SASL mechanism",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClient(Config{
				Brokers:            tt.brokers, // Broker 地址列表
				Topic:              "orders",   // 订单事件 Topic
				ExpectedPartitions: 2,          // Topic 预期分区数
				SASL:               tt.auth,    // SASL 认证配置
			})

			if err == nil {
				client.Close()
				t.Fatal("expected configuration error")
			}

			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
		})
	}
}

// TestNewClientOptions 验证公共配置和调用方选项同时生效
func TestNewClientOptions(t *testing.T) {
	c := Config{
		Brokers:            []string{"localhost:9092"}, // Broker 地址列表
		Topic:              "orders",                   // 订单事件 Topic
		ExpectedPartitions: 2,                          // Topic 预期分区数
		SASL: SASLConfig{
			Enabled:   true,            // 启用 SASL
			Mechanism: "scram-sha-512", // 认证机制
			Username:  "test",          // 认证用户名
			Password:  "test",          // 认证密码
		},
	}

	// 创建客户端并传入额外配置
	client, err := NewClient(c, kgo.ClientID("order-test"))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	// 验证 Broker 地址
	brokers, ok := client.OptValue(kgo.SeedBrokers).([]string)
	if !ok || len(brokers) != 1 || brokers[0] != c.Brokers[0] {
		t.Fatal("unexpected seed brokers")
	}

	// 验证调用方传入的客户端标识
	if client.OptValue(kgo.ClientID) != "order-test" {
		t.Fatal("unexpected client ID")
	}

	// 验证 SASL 认证机制
	mechanisms, ok := client.OptValue(kgo.SASL).([]sasl.Mechanism)
	if !ok || len(mechanisms) != 1 || mechanisms[0].Name() != "SCRAM-SHA-512" {
		t.Fatal("unexpected SASL mechanism")
	}
}

// ==================== Topic 元数据测试 ====================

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

// TestLoadTopicMetadataInvalidConfig 验证配置非法时不请求 Kafka
func TestLoadTopicMetadataInvalidConfig(t *testing.T) {
	for _, c := range []Config{
		{Topic: "", ExpectedPartitions: 2},
		{Topic: "orders ", ExpectedPartitions: 2},
		{Topic: "orders", ExpectedPartitions: 0},
		{Topic: "orders", ExpectedPartitions: -1},
	} {
		client := &testMetadataClient{}

		_, err := LoadTopicMetadata(t.Context(), client, c)
		if err == nil || client.request != nil {
			t.Fatalf("expected local rejection for topic %q, partitions %d", c.Topic, c.ExpectedPartitions)
		}
	}
}

// TestLoadTopicMetadata 验证 Topic 元数据及各层错误处理
func TestLoadTopicMetadata(t *testing.T) {
	c := Config{
		Topic:              "p9-game-order-events", // 订单事件 Topic
		ExpectedPartitions: 2,                      // Topic 预期分区数
	}

	topicID := uuid.New()

	// 每个场景单独构造元数据
	metadata := func(partitions ...int32) *kmsg.MetadataResponse {
		topic := kmsg.NewMetadataResponseTopic()
		topic.Topic = &c.Topic
		topic.TopicID = topicID

		for _, id := range partitions {
			topic.Partitions = append(topic.Partitions, kmsg.MetadataResponseTopicPartition{
				Partition: id, // 分区编号
			})
		}

		resp := kmsg.NewPtrMetadataResponse()
		resp.Topics = []kmsg.MetadataResponseTopic{topic}
		return resp
	}

	// Topic 不存在
	missing := metadata()
	missing.Topics[0].ErrorCode = kerr.UnknownTopicOrPartition.Code

	// 返回其他 Topic 的元数据
	other := metadata(0, 1)
	other.Topics[0].Topic = new("other")

	// 缺少 Topic 名称
	noName := metadata(0, 1)
	noName.Topics[0].Topic = nil

	// 缺少 Topic 唯一标识
	noID := metadata(0, 1)
	noID.Topics[0].TopicID = uuid.Nil

	// 缺少 Topic 访问权限
	denied := metadata()
	denied.Topics[0].ErrorCode = kerr.TopicAuthorizationFailed.Code

	// Kafka 元数据响应异常
	failed := metadata(0, 1)
	failed.ErrorCode = kerr.UnknownServerError.Code

	// 分区 Leader 不可用
	unavailable := metadata(0, 1)
	unavailable.Topics[0].Partitions[1].ErrorCode = kerr.LeaderNotAvailable.Code

	tests := []struct {
		name       string                 // 测试场景
		response   *kmsg.MetadataResponse // 模拟元数据
		requestErr error                  // 请求错误
		wantErr    error                  // 预期保留的原始错误
		wantText   string                 // 预期错误信息片段
	}{
		{name: "matching partitions", response: metadata(0, 1)},
		{name: "unordered partitions", response: metadata(1, 0)},
		{name: "too few partitions", response: metadata(0), wantText: "expected 2, got 1"},
		{name: "too many partitions", response: metadata(0, 1, 2), wantText: "expected 2, got 3"},
		{name: "negative partition ID", response: metadata(-1, 1), wantText: "invalid partition ID -1"},
		{name: "out of range partition ID", response: metadata(0, 2), wantText: "invalid partition ID 2"},
		{name: "duplicate partition ID", response: metadata(0, 0), wantText: "duplicate partition ID 0"},
		{name: "unknown topic", response: missing, wantErr: kerr.UnknownTopicOrPartition},
		{name: "request timeout", requestErr: context.DeadlineExceeded, wantErr: context.DeadlineExceeded},
		{name: "empty response", wantText: "empty metadata response"},
		{name: "no topics", response: kmsg.NewPtrMetadataResponse(), wantText: "got 0 topics"},
		{name: "wrong topic", response: other, wantText: "missing metadata"},
		{name: "missing topic name", response: noName, wantText: "missing metadata"},
		{name: "missing topic ID", response: noID, wantText: "missing topic ID"},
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

			got, err := LoadTopicMetadata(t.Context(), client, c)

			// 只查询订单事件 Topic 且禁止自动创建
			req := client.request
			if req == nil || req.AllowAutoTopicCreation || len(req.Topics) != 1 {
				t.Fatalf("unexpected metadata request: %+v", req)
			}

			if name := req.Topics[0].Topic; name == nil || *name != c.Topic {
				t.Fatal("unexpected metadata topic")
			}

			// 校验成功时返回完整的 Topic 元数据
			if tt.wantErr == nil && tt.wantText == "" {
				if err != nil {
					t.Fatal(err)
				}

				want := TopicMetadata{
					Name:           c.Topic,              // Topic 名称
					ID:             topicID,              // Topic 唯一标识
					PartitionCount: c.ExpectedPartitions, // Topic 分区数
				}

				if got != want {
					t.Fatalf("expected %+v, got %+v", want, got)
				}
				return
			}

			// 校验失败时不能返回部分有效的元数据
			if got != (TopicMetadata{}) {
				t.Fatalf("unexpected metadata on failure: %+v", got)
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
				t.Fatalf("expected %q in %v, got %v", tt.wantText, err, err)
			}
		})
	}
}

// TestCheckTopicPartitions 验证分区校验入口保留元数据查询错误
func TestCheckTopicPartitions(t *testing.T) {
	c := Config{
		Topic:              "p9-game-order-events", // 订单事件 Topic
		ExpectedPartitions: 2,                      // Topic 预期分区数
	}

	client := &testMetadataClient{
		err: context.DeadlineExceeded, // 模拟元数据请求超时
	}

	err := CheckTopicPartitions(t.Context(), client, c)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}
