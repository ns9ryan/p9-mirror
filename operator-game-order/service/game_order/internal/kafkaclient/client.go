package kafkaclient

import (
	"context"
	"fmt"
	"strings"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// ==================== Kafka 配置 ====================

// Config 订单事件生产与消费共用的 Kafka 配置
type Config struct {
	Brokers            []string // Kafka Broker 地址列表
	Topic              string   // 订单事件 Topic
	ExpectedPartitions int      // Topic 预期分区数

	SASL SASLConfig `json:",optional"` // SASL 认证配置
}

// SASLConfig Kafka SASL 认证配置
type SASLConfig struct {
	Enabled   bool   `json:",default=false"` // 是否启用 SASL
	Mechanism string `json:",optional"`      // 认证机制
	Username  string `json:",optional"`      // 认证用户名
	Password  string `json:",optional"`      // 认证密码
}

// validateTopic 校验事件主题和预期分区数
func (c Config) validateTopic() error {
	if c.Topic == "" || strings.TrimSpace(c.Topic) != c.Topic {
		return fmt.Errorf("kafka: invalid topic")
	}

	if c.ExpectedPartitions <= 0 {
		return fmt.Errorf("kafka: topic %q requires positive ExpectedPartitions, got %d", c.Topic, c.ExpectedPartitions)
	}

	return nil
}

// ==================== 客户端初始化 ====================

// NewClient 创建 Kafka 客户端, 调用方提供生产或消费选项
func NewClient(c Config, options ...kgo.Opt) (*kgo.Client, error) {
	// 校验本地 Topic 配置
	if err := c.validateTopic(); err != nil {
		return nil, err
	}

	// 校验 Kafka Broker 地址
	if len(c.Brokers) == 0 {
		return nil, fmt.Errorf("kafka: empty brokers")
	}

	for _, broker := range c.Brokers {
		if broker == "" || strings.TrimSpace(broker) != broker {
			return nil, fmt.Errorf("kafka: invalid broker address")
		}
	}

	// 初始化 Kafka 客户端配置
	opts := make([]kgo.Opt, 0, len(options)+2)
	opts = append(opts, kgo.SeedBrokers(c.Brokers...))

	// 配置 SASL 认证
	auth := c.SASL
	if auth.Enabled {
		if auth.Username == "" || auth.Password == "" {
			return nil, fmt.Errorf("kafka: SASL username and password are required")
		}

		switch strings.ToUpper(strings.TrimSpace(auth.Mechanism)) {
		// 使用 SCRAM-SHA-512 认证
		case "SCRAM-SHA-512":
			credentials := scram.Auth{
				User: auth.Username, // 认证用户名
				Pass: auth.Password, // 认证密码
			}

			opts = append(opts, kgo.SASL(credentials.AsSha512Mechanism()))

		default:
			return nil, fmt.Errorf("kafka: unsupported SASL mechanism %q", auth.Mechanism)
		}
	}

	// 合并调用方传入的生产或消费选项
	opts = append(opts, options...)

	// 创建 Kafka 客户端
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka: create client: %w", err)
	}

	return client, nil
}

// ==================== Topic 启动校验 ====================

// CheckTopicPartitions 核对订单事件 Topic 的实际分区数
func CheckTopicPartitions(ctx context.Context, client kmsg.Requestor, c Config) error {
	// 配置非法时禁止请求 Kafka
	if err := c.validateTopic(); err != nil {
		return err
	}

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
