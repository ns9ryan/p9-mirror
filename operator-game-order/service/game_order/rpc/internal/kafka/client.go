package kafka

import (
	"fmt"
	"strings"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// Config 游戏订单Kafka配置
type Config struct {
	Brokers []string   // Kafka Broker地址列表
	Topic   string     // 游戏订单事件Topic
	SASL    SASLConfig `json:",optional"` // SASL认证配置
}

// SASLConfig Kafka SASL认证配置
type SASLConfig struct {
	Enabled   bool   `json:",default=false"` // 是否启用SASL
	Mechanism string `json:",optional"`      // 认证机制
	Username  string `json:",optional"`      // 认证用户名
	Password  string `json:",optional"`      // 认证密码
}

// NewClient 创建统一配置的Kafka客户端
func NewClient(brokers []string, saslConfig SASLConfig, options ...kgo.Opt) (*kgo.Client, error) {
	// 校验Kafka Broker地址
	if len(brokers) == 0 {
		return nil, fmt.Errorf("kafka: empty brokers")
	}

	for _, broker := range brokers {
		if broker == "" || strings.TrimSpace(broker) != broker {
			return nil, fmt.Errorf("kafka: invalid broker address")
		}
	}

	// 初始化Kafka客户端配置
	clientOptions := make([]kgo.Opt, 0, len(options)+2)
	clientOptions = append(clientOptions, kgo.SeedBrokers(brokers...))

	// 配置SASL认证, 当前使用SASL_PLAINTEXT
	if saslConfig.Enabled {
		// 校验认证用户名和密码
		if saslConfig.Username == "" || saslConfig.Password == "" {
			return nil, fmt.Errorf("kafka: SASL username and password are required")
		}

		// 根据认证机制配置认证方式
		switch strings.ToUpper(strings.TrimSpace(saslConfig.Mechanism)) {
		case "SCRAM-SHA-512":
			clientOptions = append(clientOptions, kgo.SASL(
				scram.Auth{
					User: saslConfig.Username, // 认证用户名
					Pass: saslConfig.Password, // 认证密码
				}.AsSha512Mechanism(),
			))

		default:
			return nil, fmt.Errorf("kafka: unsupported SASL mechanism %q", saslConfig.Mechanism)
		}
	}

	// 合并调用方传入的扩展配置
	clientOptions = append(clientOptions, options...)

	// 创建Kafka客户端
	client, err := kgo.NewClient(clientOptions...)
	if err != nil {
		return nil, fmt.Errorf("kafka: create client: %w", err)
	}

	return client, nil
}

// NewProducer 创建游戏订单事件生产者
func NewProducer(c Config) (*kgo.Client, error) {
	// 校验订单事件Topic
	if c.Topic == "" || strings.TrimSpace(c.Topic) != c.Topic {
		return nil, fmt.Errorf("kafka: invalid topic")
	}

	// 创建Kafka生产者
	return NewClient(
		c.Brokers,                          // Kafka Broker地址列表
		c.SASL,                             // SASL认证配置
		kgo.DefaultProduceTopic(c.Topic),   // 默认订单事件Topic
		kgo.RequiredAcks(kgo.AllISRAcks()), // 等待所有同步副本确认
	)
}
