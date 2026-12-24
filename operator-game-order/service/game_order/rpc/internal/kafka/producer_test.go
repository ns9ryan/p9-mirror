package kafka

import (
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
)

// TestNewProducer 验证 Kafka 生产者配置
func TestNewProducer(t *testing.T) {
	c := kafkaclient.Config{
		Brokers:            []string{"localhost:9092"}, // Kafka Broker 地址列表
		Topic:              "p9-game-order-events",     // 订单事件 Topic
		ExpectedPartitions: 2,                          // Topic 预期分区数
	}

	// 创建游戏订单事件生产者
	producer, err := NewProducer(c)
	if err != nil {
		t.Fatalf("create kafka producer: %v", err)
	}
	defer producer.Close()

	// 验证默认 Topic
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
			producer, err := NewProducer(kafkaclient.Config{
				Brokers:            []string{"localhost:9092"}, // Kafka Broker 地址列表
				Topic:              tt.topic,                   // 订单事件 Topic
				ExpectedPartitions: tt.partitions,              // Topic 预期分区数
			})

			if err == nil {
				producer.Close()
				t.Fatal("expected producer configuration error")
			}
		})
	}
}
