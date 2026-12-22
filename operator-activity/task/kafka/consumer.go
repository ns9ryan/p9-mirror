// Package kafka 实现基于 xkafka 的 Kafka 消费者。
// 新版本：使用批次处理，按批次聚合消息并批量写入 Redis，只有成功写入后才提交 Offset
package kafka

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zeromicro/go-queue/kq"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/queue"
	"github.com/zeromicro/go-zero/core/service"
	cache "oa.98ent.com/p9/common/modules/cache"
	xkafka "oa.98ent.com/p9/common/xkafka"
	"oa.98ent.com/p9/operator-activity/task/config"
	"oa.98ent.com/p9/operator-activity/task/constants"
	taskqueue "oa.98ent.com/p9/operator-activity/task/queue"
	"oa.98ent.com/p9/operator-activity/task/types"
	"oa.98ent.com/p9/operator-activity/task/utils"
)

// StartKq 启动 Kafka 消费者
// 订阅所有定义的 topic，消费消息并推送到 RedisQueue
// redisQueue: 接收事件的 Redis 队列
// brokers: Kafka broker 地址列表
func StartKq(ctx context.Context, redisQueue *taskqueue.RedisQueue, cfg config.KafkaConfig) []queue.MessageQueue {
	if redisQueue == nil {
		logx.Error("[kq] redis queue is nil")
		return nil
	}
	if len(cfg.Brokers) == 0 {
		logx.Error("[kq] brokers is empty")
		return nil
	}

	var queues []queue.MessageQueue
	consumerGroup := cfg.ACLPrefix + "operator-activity-task"
	// 为每个 topic 创建独立的消费者
	for _, topic := range constants.AllTopics {
		conf := kq.KqConf{
			ServiceConf: service.ServiceConf{},
			Brokers:     cfg.Brokers,
			Group:       consumerGroup,
			Topic:       topic,
			Offset:      "last",
			Consumers:   1,
			Processors:  4,
			ForceCommit: false,
			MinBytes:    1,
			MaxBytes:    10485760, // 10MB
		}
		if cfg.Username != "" && cfg.Password != "" {
			conf.Username = cfg.Username
			conf.Password = cfg.Password
		}
		if cfg.CaFile != "" {
			conf.CaFile = cfg.CaFile
		}
		logx.Infof(
			"[Kafka配置] brokers=%v username=%q password_set=%t ca_file=%q",
			cfg.Brokers,
			cfg.Username,
			cfg.Password != "",
			cfg.CaFile,
		)

		// 创建消息处理器
		handler := createBatchMessageHandler(redisQueue)
		q := xkafka.Consume(conf, handler)
		if q != nil {
			queues = append(queues, q)
			logx.Infof("[Kafka消费者] 消费者已启动: topic=%s, group=%s, offset=%s", topic, consumerGroup, conf.Offset)
		} else {
			logx.Errorf("[Kafka消费者] 启动消费者失败: topic=%s", topic)
		}
	}

	logx.Infof("[kq-batch] kafka batch consumer started, total topics subscribed=%d", len(queues))
	return queues
}

// createBatchMessageHandler 创建批次消息处理函数
// 将 Kafka 消息通过 KafkaBatchConsumer 处理（聚合、批量写入 Redis）
func createBatchMessageHandler(redisQueue *taskqueue.RedisQueue) xkafka.Handler {
	return func(ctx context.Context, msg xkafka.Message) error {
		return handle(ctx, redisQueue, msg)
	}
}

// StopKq 优雅停止所有消费者
// 在停止之前 Flush 所有待处理的批次
func StopKq(queues []queue.MessageQueue) {
	// 停止所有消费者
	xkafka.StopMany(queues)
	logx.Info("[kq-batch] kafka batch consumers stopped")
}

func handle(ctx context.Context, redisQueue *taskqueue.RedisQueue, msg xkafka.Message) error {
	logger := logx.WithContext(ctx)
	logger.Infof("[kafka批消费者] 开始处理消息 topic=%s partition=%d offset=%d value_len=%d",
		msg.Topic, msg.Partition, msg.Offset, len(msg.Value))

	// 第一步：解析消息
	event, err := decodeMessage(msg)
	if err != nil {
		logger.Errorf("[kafka批消费者] 消息解析失败 topic=%s partition=%d offset=%d: %v",
			msg.Topic, msg.Partition, msg.Offset, err)
		// 解析失败，消息无法恢复，跳过（提交 Offset）
		return nil
	}

	// 设置事件的 Kafka 元数据和周期键
	event.KafkaID = fmt.Sprintf("%s_%d_%d", msg.Topic, msg.Partition, msg.Offset)
	event.Topic = msg.Topic
	event.Partition = msg.Partition
	event.Offset = msg.Offset

	// 计算周期键
	taskCode := constants.EventTypeToTaskCode[event.EventType]
	if taskCode == "" {
		logger.Errorf("[kafka批消费者] 未知的事件类型，跳过处理: event_type=%s, operator_code=%s, kafka_id=%s, trace_id=%s",
			event.EventType, event.OperatorCode, event.KafkaID, event.TraceID)
		return nil
	}
	event.TaskCode = taskCode

	taskConfig, err := redisQueue.GetTaskConfig(ctx, event.OperatorCode, taskCode)
	if err != nil {
		logger.Errorf("[kafka批消费者] 获取任务配置失败: %v", err)
		// 任务配置查询失败，重试
		return err
	}

	event.PeriodKey = utils.CalculatePeriodKey(taskConfig, event.OccurredAt)
	// 内存去重校验
	field := utils.FieldKey(event, event.PeriodKey)
	if IsDuplicate(ctx, field) {
		logger.Infof("[kafka批消费者] 周期键重复，跳过处理 field=%s", field)
		return nil
	}

	event.MaxRetry = constants.MaxTaskRetries

	// 立即写入 Redis
	if err := redisQueue.DispatchTaskEventToBatch(ctx, event); err != nil {
		logger.Errorf("[kafka批消费者] 写入批次到redis失败: %v", err)
		return fmt.Errorf("写入批次失败: %w", err)
	}

	logger.Debugf("[kafka批消费者] 消息已处理并写入redis topic=%s event_type=%s member_id=%d trace_id=%s",
		msg.Topic, event.EventType, event.MemberID, event.TraceID)
	// 标记为已处理，以空结构体为值节省内存
	cache.OneDayCache.SetCache(field, struct{}{})

	return nil
}

func decodeMessage(msg xkafka.Message) (*types.Event, error) {
	// 第一步：解析 Kafka 消息为 types.Payload
	payload, err := xkafka.DecodePayload([]byte(msg.Value))
	if err != nil {
		return nil, fmt.Errorf("payload解析失败: %w", err)
	}

	// 第二步：将 payload.Data 解析为 types.Event
	var event types.Event
	if err := json.Unmarshal([]byte(payload.Data), &event); err != nil {
		return nil, fmt.Errorf("事件解析失败: %w", err)
	}

	return &event, nil
}

// IsDuplicate 使用分布式缓存进行去重校验
// 使用 OneDayCache，自动过期机制，支持分布式环境
func IsDuplicate(ctx context.Context, field string) bool {
	// 检查缓存中是否存在该字段
	if _, exists := cache.OneDayCache.GetCache(field); exists {
		return true
	}
	return false
}
