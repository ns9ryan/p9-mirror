package queue

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/operator-activity/task/constants"
	"oa.98ent.com/p9/operator-activity/task/types"
	"oa.98ent.com/p9/operator-activity/task/utils"
)

// BatchAggregator 批次聚合器
// 简化设计：每个时间窗口对应一个 Redis Key
// 不限制消息数量，直接按时间窗口分组
type BatchAggregator struct {
	logger logx.Logger
}

// NewBatchAggregator 创建新的批次聚合器
func NewBatchAggregator(logger logx.Logger) *BatchAggregator {
	return &BatchAggregator{
		logger: logger,
	}
}

// ========== 批次写入相关函数 ==========

// 任务事件写入批次
func (rq *RedisQueue) DispatchTaskEventToBatch(ctx context.Context, event *types.Event) error {
	batchPrefix := constants.RedisPrefixTask
	return rq.WriteBatchToRedis(ctx, batchPrefix, event)
}

// 派发奖励事件写入批次
func (rq *RedisQueue) DispatchPayoutEventToBatch(ctx context.Context, event *types.Event) error {
	batchPrefix := constants.RedisPrefixPayout
	return rq.WriteBatchToRedis(ctx, batchPrefix, event)
}

// WriteBatchToRedis 将事件数据写入 Redis Hash
// 使用 HSet 原子地写入单个字段
// 对于重试事件，优先使用 OccurredAt 保证同一事件的所有重试都在同一批次
// 返回: 错误信息
func (rq *RedisQueue) WriteBatchToRedis(ctx context.Context, batchPrefix string, event *types.Event) error {
	if event == nil {
		return fmt.Errorf("没有要写入的事件")
	}

	// 计算时间窗口：优先使用事件的原始发生时间（StoredAt）
	// 这样重试事件可以和原事件归到同一批次，避免生成过多的小批次
	// var timeWindow string
	// if !event.StoredAt.IsZero() {
	// 	timeWindow = event.StoredAt.Format(constants.BatchTimeWindowFormat)
	// } else {
	// 	timeWindow = time.Now().Format(constants.BatchTimeWindowFormat)
	// }

	// batchDataKey := rq.GetBatchDataKey(batchPrefix, event.BatchID)

	// 生成 Hash Field
	field := utils.FieldKey(event, event.PeriodKey)

	batchDataKey := rq.GetBatchDataKey(batchPrefix, "queue")

	// 序列化事件为 JSON
	data, err := json.Marshal(event)
	if err != nil {
		rq.Errorf("序列化事件失败: field=%s, err=%v", field, err)
		return fmt.Errorf("事件序列化失败: %w", err)
	}

	// 写入到 Redis Hash
	if err := rq.client.HSet(ctx, batchDataKey, field, string(data)).Err(); err != nil {
		rq.Errorf("写入批次失败: key=%s, field=%s, err=%v", batchDataKey, field, err)
		return fmt.Errorf("写入批次失败: %w", err)
	}

	rq.Debugf("批次数据写入成功: key=%s, field=%s, retryCount=%d", batchDataKey, field, event.RetryCount)
	return nil
}

// DeleteBatchFromRedis 删除已处理的批次 Key
// 处理完成后调用此方法清理数据
func (rq *RedisQueue) DeleteBatchFromRedis(ctx context.Context, batchDataKey string, fields []string) error {
	// 如果没有字段要删除，直接返回
	if len(fields) == 0 {
		rq.Infof("没有字段需要删除: key=%s", batchDataKey)
		return nil
	}

	result, err := rq.client.HDel(ctx, batchDataKey, fields...).Result()
	if err != nil {
		rq.Errorf("删除批次字段失败: key=%s, fields=%v, err=%v", batchDataKey, fields, err)
		return fmt.Errorf("删除批次字段失败: %w", err)
	}

	if result == 0 {
		rq.Errorf("批次字段不存在或已删除: key=%s, fields=%v", batchDataKey, fields)
	} else {
		rq.Debugf("批次字段已删除: key=%s, fields=%v", batchDataKey, fields)
	}

	return nil
}

// ReadBatchFromRedis 从 Redis 读取整个批次的所有事件
// 返回: 事件列表、错误信息
func (rq *RedisQueue) ReadBatchFromRedis(ctx context.Context, batchDataKey string) ([]*types.Event, error) {
	result, err := rq.client.HGetAll(ctx, batchDataKey).Result()
	if err != nil {
		rq.Errorf("读取批次数据失败: key=%s, err=%v", batchDataKey, err)
		return nil, fmt.Errorf("读取批次失败: %w", err)
	}

	if len(result) == 0 {
		return []*types.Event{}, nil
	}

	var events []*types.Event
	for field, data := range result {
		var event types.Event
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			rq.Errorf("反序列化事件失败: field=%s, data=%s, err=%v", field, data, err)
			return nil, fmt.Errorf("JSON解析失败: field=%s, err=%w", field, err)
		}
		events = append(events, &event)
	}

	rq.Debugf("批次读取成功: key=%s, 事件数=%d", batchDataKey, len(events))
	return events, nil
}

// GetBatchSize 获取批次中的字段总数
func (rq *RedisQueue) GetBatchSize(ctx context.Context, batchDataKey string) (int64, error) {
	result, err := rq.client.HLen(ctx, batchDataKey).Result()
	if err != nil {
		rq.Errorf("获取批次大小失败: key=%s, err=%v", batchDataKey, err)
		return 0, fmt.Errorf("获取批次大小失败: %w", err)
	}
	return result, nil
}
