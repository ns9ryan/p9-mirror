package kafka

import (
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
)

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
		Brokers: []string{"localhost:9092"}, // Kafka Broker地址列表
		Topic:   "p9-game-order-events",     // 游戏订单事件Topic
	}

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

// TestNewProducerInvalidTopic 验证非法Topic配置
func TestNewProducerInvalidTopic(t *testing.T) {
	producer, err := NewProducer(Config{
		Brokers: []string{"localhost:9092"}, // Kafka Broker地址列表
	})

	if err == nil {
		producer.Close()
		t.Fatal("expected invalid topic error")
	}
}
