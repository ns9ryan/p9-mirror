// 本文件负责消息投递位置、事件解析结果和原文指纹。
package ingest

import (
	"crypto/sha256"

	"github.com/segmentio/kafka-go"
)

// messagePosition identifies a Kafka delivery without retaining its transport buffers.
type messagePosition struct {
	topic     string
	partition int
	offset    int64
}

type delivery struct {
	position    messagePosition
	fingerprint [32]byte
	event       row
	rejection   string
}

// parseDelivery 读取消息位置和内容指纹，并解析审计事件或拒绝原因。
func parseDelivery(message kafka.Message) delivery {
	d := delivery{
		position:    messagePosition{topic: message.Topic, partition: message.Partition, offset: message.Offset},
		fingerprint: sha256.Sum256(message.Value),
	}
	r, keep, err := decode(message.Key, message.Value)
	switch {
	case err != nil:
		d.rejection = "invalid_envelope"
	case !keep:
		d.rejection = "unsupported_event_type"
	default:
		d.event = r
	}
	return d
}
