package kafka

import (
	"context"
	"fmt"
	"strings"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// Config 游戏订单Kafka配置
type Config struct {
	Brokers            []string // Kafka Broker地址列表
	Topic              string   // 游戏订单事件Topic
	ExpectedPartitions int      // Topic预期分区数

	SASL SASLConfig `json:",optional"` // SASL认证配置
}

// SASLConfig Kafka SASL认证配置
type SASLConfig struct {
	Enabled   bool   `json:",default=false"` // 是否启用SASL
	Mechanism string `json:",optional"`      // 认证机制
	Username  string `json:",optional"`      // 认证用户名
	Password  string `json:",optional"`      // 认证密码
}

// ==================== 客户端初始化 ====================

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
		// 使用 SCRAM-SHA-512 认证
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

	// 分区数必须由部署配置明确指定
	if c.ExpectedPartitions <= 0 {
		return nil, fmt.Errorf("kafka: topic %q requires positive ExpectedPartitions, got %d", c.Topic, c.ExpectedPartitions)
	}

	// 创建Kafka生产者
	return NewClient(
		c.Brokers,                          // Kafka Broker地址列表
		c.SASL,                             // SASL认证配置
		kgo.DefaultProduceTopic(c.Topic),   // 默认订单事件Topic
		kgo.RequiredAcks(kgo.AllISRAcks()), // 等待所有同步副本确认
	)
}

// ==================== Topic 启动校验 ====================

// CheckTopicPartitions 核对订单事件 Topic 的实际分区数
func CheckTopicPartitions(ctx context.Context, client kmsg.Requestor, c Config) error {
	// 只查询目标 Topic, 禁止因配置错误自动建 Topic
	target := kmsg.NewMetadataRequestTopic()
	target.Topic = &c.Topic

	req := kmsg.NewPtrMetadataRequest()
	req.Topics = []kmsg.MetadataRequestTopic{target}
	req.AllowAutoTopicCreation = false

	// 检查请求结果和响应级错误
	resp, err := req.RequestWith(ctx, client)
	if err != nil {
		return fmt.Errorf("kafka: request metadata for topic %q: %w", c.Topic, err)
	}
	if resp == nil {
		return fmt.Errorf("kafka: empty metadata response for topic %q", c.Topic)
	}
	if err := kerr.ErrorForCode(resp.ErrorCode); err != nil {
		return fmt.Errorf("kafka: metadata for topic %q: %w", c.Topic, err)
	}

	// 确认返回的是目标 Topic
	if len(resp.Topics) != 1 {
		return fmt.Errorf("kafka: expected metadata for topic %q only, got %d topics", c.Topic, len(resp.Topics))
	}

	topic := resp.Topics[0]
	if err := kerr.ErrorForCode(topic.ErrorCode); err != nil {
		return fmt.Errorf("kafka: describe topic %q: %w", c.Topic, err)
	}
	if topic.Topic == nil || *topic.Topic != c.Topic {
		return fmt.Errorf("kafka: missing metadata for topic %q", c.Topic)
	}

	// 分区数变化可能导致同一订单的后续事件进入其他分区
	if actual := len(topic.Partitions); actual == 0 || actual != c.ExpectedPartitions {
		return fmt.Errorf("kafka: topic %q partition count mismatch: expected %d, got %d", c.Topic, c.ExpectedPartitions, actual)
	}

	// 分区数一致时仍须检查各分区返回的错误
	for _, partition := range topic.Partitions {
		if err := kerr.ErrorForCode(partition.ErrorCode); err != nil {
			return fmt.Errorf("kafka: topic %q partition %d: %w", c.Topic, partition.Partition, err)
		}
	}

	return nil
}
