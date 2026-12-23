// 本文件负责Kafka 审计上报写入器配置。
package report

import (
	"time"

	"github.com/segmentio/kafka-go"
)

// NewKafkaWriter 创建等待 broker 确认的 Kafka 事件写入器。
func NewKafkaWriter(brokers []string, topic string) *kafka.Writer {
	return &kafka.Writer{
		Addr:                   kafka.TCP(brokers...),
		Topic:                  topic,
		Balancer:               &kafka.Hash{},
		RequiredAcks:           kafka.RequireAll,
		Async:                  false,
		AllowAutoTopicCreation: false,
		BatchTimeout:           10 * time.Millisecond,
		ReadTimeout:            3 * time.Second,
		WriteTimeout:           3 * time.Second,
		MaxAttempts:            2,
	}
}
