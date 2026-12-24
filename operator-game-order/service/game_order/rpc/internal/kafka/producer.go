package kafka

import (
	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
)

// NewProducer 创建游戏订单事件生产者
func NewProducer(c kafkaclient.Config) (*kgo.Client, error) {
	return kafkaclient.NewClient(
		c,                                  // Kafka 公共配置
		kgo.DefaultProduceTopic(c.Topic),   // 默认订单事件 Topic
		kgo.RequiredAcks(kgo.AllISRAcks()), // 等待所有同步副本确认
	)
}
