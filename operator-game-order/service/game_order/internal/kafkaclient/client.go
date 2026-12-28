package kafkaclient

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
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

	// 合并调用方传入的扩展配置
	opts = append(opts, options...)

	// 创建 Kafka 客户端
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka: create client: %w", err)
	}

	return client, nil
}

// ==================== Topic 元数据 ====================

// TopicMetadata 保存校验通过的订单事件 Topic 元数据
type TopicMetadata struct {
	Name           string    // Topic 名称
	ID             uuid.UUID // Topic 唯一标识
	PartitionCount int       // Topic 分区数
}

// LoadTopicMetadata 获取并校验订单事件 Topic 元数据
func LoadTopicMetadata(ctx context.Context, client kmsg.Requestor, c Config) (TopicMetadata, error) {
	// 配置非法时禁止请求 Kafka
	if err := c.validateTopic(); err != nil {
		return TopicMetadata{}, err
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
		return TopicMetadata{}, fmt.Errorf("kafka: request metadata for topic %q: %w", c.Topic, err)
	}
	if resp == nil {
		return TopicMetadata{}, fmt.Errorf("kafka: empty metadata response for topic %q", c.Topic)
	}
	if err := kerr.ErrorForCode(resp.ErrorCode); err != nil {
		return TopicMetadata{}, fmt.Errorf("kafka: metadata for topic %q: %w", c.Topic, err)
	}

	// 确认返回的是目标 Topic
	if len(resp.Topics) != 1 {
		return TopicMetadata{}, fmt.Errorf("kafka: expected metadata for topic %q only, got %d topics", c.Topic, len(resp.Topics))
	}

	topic := resp.Topics[0]
	if err := kerr.ErrorForCode(topic.ErrorCode); err != nil {
		return TopicMetadata{}, fmt.Errorf("kafka: describe topic %q: %w", c.Topic, err)
	}
	if topic.Topic == nil || *topic.Topic != c.Topic {
		return TopicMetadata{}, fmt.Errorf("kafka: missing metadata for topic %q", c.Topic)
	}

	// 缺少 Topic ID 时无法判断同名 Topic 是否被重建
	topicID := uuid.UUID(topic.TopicID)
	if topicID == uuid.Nil {
		return TopicMetadata{}, fmt.Errorf("kafka: missing topic ID for topic %q", c.Topic)
	}

	// 校验分区数量及分区编号
	if err := validatePartitions(c, topic.Partitions); err != nil {
		return TopicMetadata{}, err
	}

	return TopicMetadata{
		Name:           c.Topic,               // Topic 名称
		ID:             topicID,               // Topic 唯一标识
		PartitionCount: len(topic.Partitions), // Topic 分区数
	}, nil
}

// validatePartitions 校验分区数量及分区编号的完整性
func validatePartitions(c Config, partitions []kmsg.MetadataResponseTopicPartition) error {
	partitionCount := len(partitions)

	// 分区数量变化可能导致同一订单的后续事件进入其他分区
	if partitionCount != c.ExpectedPartitions {
		return fmt.Errorf("kafka: topic %q partition count mismatch: expected %d, got %d", c.Topic, c.ExpectedPartitions, partitionCount)
	}

	// 记录各分区编号是否已出现
	partitionExists := make([]bool, partitionCount)

	for _, partition := range partitions {
		partitionID := partition.Partition

		// 检查分区级错误
		if err := kerr.ErrorForCode(partition.ErrorCode); err != nil {
			return fmt.Errorf("kafka: topic %q partition %d: %w", c.Topic, partitionID, err)
		}

		// 校验分区编号范围
		if partitionID < 0 || int(partitionID) >= partitionCount {
			return fmt.Errorf("kafka: topic %q invalid partition ID %d", c.Topic, partitionID)
		}

		// 分区编号不能重复
		if partitionExists[partitionID] {
			return fmt.Errorf("kafka: topic %q duplicate partition ID %d", c.Topic, partitionID)
		}

		partitionExists[partitionID] = true
	}

	return nil
}

// CheckTopicPartitions 核对订单事件 Topic 的实际分区数
func CheckTopicPartitions(ctx context.Context, client kmsg.Requestor, c Config) error {
	_, err := LoadTopicMetadata(ctx, client, c)
	return err
}
