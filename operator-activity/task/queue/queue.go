package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/taskconfig"
	"oa.98ent.com/p9/operator-activity/ent/taskglobalconfig"
	"oa.98ent.com/p9/operator-activity/task/constants"
	"oa.98ent.com/p9/operator-activity/task/utils"
)

// BatchInfo 批次元数据。
type BatchInfo struct {
	BatchID  string `json:"batch_id"`
	TaskCode string `json:"task_code"`
}

// RedisQueue Redis 消息队列（基于 Hash 结构）。
// 同一 operator/member/period 的事件会覆盖，达到周期内聚合去重效果。
type RedisQueue struct {
	client      *redis.Client
	db          *ent.Client
	serviceName string
	logx.Logger
}

func NewRedisQueue(ctx context.Context, redisClient *redis.Client, db *ent.Client, serviceName string) *RedisQueue {
	return &RedisQueue{
		client:      redisClient,
		db:          db,
		Logger:      logx.WithContext(ctx),
		serviceName: serviceName,
	}
}

func (rq *RedisQueue) GetClient() *redis.Client {
	return rq.client
}

// 获取taskconfig redis缓存，如果不存在从db中获取
func (rq *RedisQueue) GetTaskConfig(ctx context.Context, operatorCode string, taskCode string) (*ent.TaskConfig, error) {
	if operatorCode == "" || taskCode == "" {
		return nil, fmt.Errorf("operatorCode和taskCode不能为空: operatorCode=%s, taskCode=%s", operatorCode, taskCode)
	}
	// 从redis缓存获取taskConfig，如果存在则直接返回
	result, err := rq.client.Get(ctx, fmt.Sprintf("%s:task_config:%s:%s", rq.serviceName, operatorCode, taskCode)).Result()
	if err == nil {
		// 将 result 反序列化为 *ent.TaskConfig 并返回
		taskConfig := &ent.TaskConfig{}
		err := json.Unmarshal([]byte(result), taskConfig)
		if err == nil {
			return taskConfig, nil
		} else {
			logx.Errorf("反序列化 task_config 失败: %v", err)
		}
	}
	logx.Infof("从 Redis 获取 task_config 失败，准备从 DB 获取: operatorCode=%s, taskCode=%s", operatorCode, taskCode)
	// 如果从 Redis 获取失败，继续从 DB 获取
	taskConfig, err := rq.db.TaskConfig.Query().Where(
		taskconfig.OperatorCodeEQ(operatorCode),
		taskconfig.TaskCodeEQ(taskCode),
		taskconfig.Status(constants.TaskConfigStatusEnabled),
	).Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("查询任务配置失败: %w", err)
	}
	// 将从 DB 获取到的 taskConfig 缓存到 Redis
	data, err := json.Marshal(taskConfig)
	if err == nil {
		rq.client.Set(ctx, fmt.Sprintf("%s:task_config:%s:%s", rq.serviceName, operatorCode, taskCode), data, 0) // 不设置过期
	}
	return taskConfig, nil
}

// 获取task_global_config redis缓存，如果不存在从db中获取
func (rq *RedisQueue) GetTaskGlobalConfig(ctx context.Context, operatorCode string) (*ent.TaskGlobalConfig, error) {
	if operatorCode == "" {
		return nil, fmt.Errorf("operatorCode不能为空: operatorCode=%s", operatorCode)
	}
	// 从redis缓存获取taskGlobalConfig，如果存在则直接返回
	result, err := rq.client.Get(ctx, fmt.Sprintf("%s:task_global_config:%s", rq.serviceName, operatorCode)).Result()
	if err == nil {
		// 将 result 反序列化为 *ent.TaskGlobalConfig 并返回
		taskGlobalConfig := &ent.TaskGlobalConfig{}
		err := json.Unmarshal([]byte(result), taskGlobalConfig)
		if err == nil {
			return taskGlobalConfig, nil
		}
	}
	logx.Infof("从 Redis 获取 task_global_config 失败，准备从 DB 获取: operatorCode=%s", operatorCode)
	// 如果从 Redis 获取失败，继续从 DB 获取
	taskGlobalConfig, err := rq.db.TaskGlobalConfig.Query().Where(
		taskglobalconfig.OperatorCodeEQ(operatorCode),
	).Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("查询全局任务配置失败: %w", err)
	}
	// 将从 DB 获取到的 taskGlobalConfig 缓存到 Redis
	data, err := json.Marshal(taskGlobalConfig)
	if err == nil {
		rq.client.Set(ctx, fmt.Sprintf("%s:task_global_config:%s", rq.serviceName, operatorCode), data, 0) // 不设置过期
	}
	return taskGlobalConfig, nil
}

// InvalidateTaskConfigCache 清除指定 task_config 的 Redis 缓存
// 在配置更新后调用此方法，确保下次查询时从数据库重新加载最新配置
func (rq *RedisQueue) InvalidateTaskConfigCache(ctx context.Context, operatorCode string, taskCode string) error {
	if operatorCode == "" || taskCode == "" {
		return fmt.Errorf("operatorCode和taskCode不能为空: operatorCode=%s, taskCode=%s", operatorCode, taskCode)
	}

	cacheKey := fmt.Sprintf("%s:task_config:%s:%s", rq.serviceName, operatorCode, taskCode)
	result := rq.client.Del(ctx, cacheKey)

	if result.Err() != nil {
		rq.Errorf("[缓存更新] 清除 task_config 缓存失败: key=%s, err=%v", cacheKey, result.Err())
		return result.Err()
	}

	deletedCount := result.Val()
	if deletedCount > 0 {
		rq.Infof("[缓存更新] task_config 缓存已清除: operatorCode=%s, taskCode=%s", operatorCode, taskCode)
	}

	return nil
}

// 清理全局任务配置缓存
func (rq *RedisQueue) InvalidateTaskGlobalConfigCache(ctx context.Context, operatorCode string) error {
	if operatorCode == "" {
		return fmt.Errorf("operatorCode 不能为空: operatorCode=%s", operatorCode)
	}

	cacheKey := fmt.Sprintf("%s:task_global_config:%s", rq.serviceName, operatorCode)
	result := rq.client.Del(ctx, cacheKey)

	if result.Err() != nil {
		rq.Errorf("[缓存更新] 清除 task_global_config 缓存失败: key=%s, err=%v", cacheKey, result.Err())
		return result.Err()
	}

	deletedCount := result.Val()
	if deletedCount > 0 {
		rq.Infof("[缓存更新] task_global_config 缓存已清除: operatorCode=%s", operatorCode)
	}

	return nil
}

// 设置待更新全局任务配置
// 同时在ZSET中记录待生效配置，以便定时扫描
func (rq *RedisQueue) SetPendingTaskGlobalConfig(ctx context.Context, operatorCode string, taskGlobalConfig *ent.TaskGlobalConfig) error {
	if operatorCode == "" || taskGlobalConfig == nil {
		return fmt.Errorf("operatorCode 和 taskGlobalConfig 不能为空")
	}

	data, err := json.Marshal(taskGlobalConfig)
	if err != nil {
		return fmt.Errorf("序列化 taskGlobalConfig 失败: %w", err)
	}

	cacheKey := fmt.Sprintf("%s:task_global_config:pending:%s", rq.serviceName, operatorCode)
	err = rq.client.Set(ctx, cacheKey, data, 0).Err() // 不设置过期
	if err != nil {
		return fmt.Errorf("设置 Redis 缓存失败: %w", err)
	}

	// 如果有生效时间，记录到ZSET中便于定时扫描
	if taskGlobalConfig.EffectTime != nil {
		setKey := fmt.Sprintf("%s:task_global_config:pending_set", rq.serviceName)
		score := float64(taskGlobalConfig.EffectTime.Unix())
		// 清除该分站在ZSET中的记录
		rq.client.ZRem(ctx, setKey, operatorCode)
		rq.client.ZAdd(ctx, setKey, &redis.Z{Score: score, Member: operatorCode})
	}

	return nil
}

func (rq *RedisQueue) GetPendingTaskGlobalConfig(ctx context.Context, operatorCode string) (*ent.TaskGlobalConfig, error) {
	if operatorCode == "" {
		return nil, fmt.Errorf("operatorCode 不能为空")
	}

	cacheKey := fmt.Sprintf("%s:task_global_config:pending:%s", rq.serviceName, operatorCode)
	data, err := rq.client.Get(ctx, cacheKey).Bytes()
	if err == nil && len(data) > 0 {
		var config ent.TaskGlobalConfig
		if err := json.Unmarshal(data, &config); err == nil {
			return &config, nil
		}
	}
	return nil, fmt.Errorf("未找到待生效的全局任务配置: operatorCode=%s", operatorCode)
}

// ScanAndUpdateEffectiveTaskGlobalConfigs 扫描待生效的任务全局配置，并在生效时间达到时更新数据库
// 该方法应该每分钟执行一次
func (rq *RedisQueue) ScanAndUpdateEffectiveTaskGlobalConfigs(ctx context.Context) error {
	// 获取当前时间（以秒为单位）
	now := time.Now().Unix()

	// 从ZSET中获取所有生效时间 <= 当前时间的分站
	setKey := fmt.Sprintf("%s:task_global_config:pending_set", rq.serviceName)
	results, err := rq.client.ZRangeByScore(ctx, setKey, &redis.ZRangeBy{
		Min: "-inf",
		Max: fmt.Sprintf("%d", now),
	}).Result()
	if err != nil {
		// ZSET 可能不存在，这不是错误
		rq.Debugf("获取待生效的全局任务配置列表失败: %v", err)
		return nil
	}

	if len(results) == 0 {
		return nil
	}

	// 对每个生效的配置进行处理
	for _, operatorCode := range results {
		// 获取待生效配置
		pendingConfig, err := rq.GetPendingTaskGlobalConfig(ctx, operatorCode)
		if err != nil {
			rq.Errorf("获取待生效配置失败: operatorCode=%s, err=%v", operatorCode, err)
			continue
		}

		// 检查生效时间是否 <= 当前时间（整秒判断）
		if pendingConfig.EffectTime != nil && pendingConfig.EffectTime.Unix() <= now {
			// 更新数据库中的全局任务配置
			updateErr := rq.db.TaskGlobalConfig.Update().
				Where(taskglobalconfig.OperatorCodeEQ(operatorCode)).
				SetAutoLevelIds(pendingConfig.AutoLevelIds).
				SetFixedLevelIds(pendingConfig.FixedLevelIds).
				SetTurnoverMultiple(pendingConfig.TurnoverMultiple).
				SetClientTypes(pendingConfig.ClientTypes).
				SetLimitDevice(pendingConfig.LimitDevice).
				SetEffectTime(*pendingConfig.EffectTime).
				SetStatus(pendingConfig.Status).
				Exec(ctx)

			if updateErr != nil {
				rq.Errorf("更新全局任务配置失败: operatorCode=%s, err=%v", operatorCode, updateErr)
				continue
			}

			rq.Infof("已更新全局任务配置: operatorCode=%s, effectTime=%d", operatorCode, pendingConfig.EffectTime.Unix())

			// 清除Redis中的pending配置
			cacheKey := fmt.Sprintf("%s:task_global_config:pending:%s", rq.serviceName, operatorCode)
			rq.client.Del(ctx, cacheKey)

			// 清除该分站在ZSET中的记录
			rq.client.ZRem(ctx, setKey, operatorCode)

			// 清除该分站的全局配置缓存，以便下次查询时重新加载
			rq.InvalidateTaskGlobalConfigCache(ctx, operatorCode)
		}
		// 打印还有多久生效
		if pendingConfig.EffectTime != nil {
			timeUntilEffect := pendingConfig.EffectTime.Unix() - now
			rq.Infof("全局任务配置 operatorCode=%s 还有 %d 秒生效", operatorCode, timeUntilEffect)
		}
	}

	return nil
}

// 设置周期键对应的设备信息到 Redis
func (rq *RedisQueue) SetMemberGlobalIDByUdidPeriodKey(ctx context.Context, udidFieldKey string, memberGlobalID string, category string) error {
	cacheKey := fmt.Sprintf("%s:device:info:%s", rq.serviceName, udidFieldKey)
	// 根据任务类型设置缓存时间
	t := utils.CalculateCategoryCacheDuration(category)
	return rq.client.Set(ctx, cacheKey, memberGlobalID, t).Err()
}

// 通过周期键获取redis中的设备信息
func (rq *RedisQueue) GetMemberGlobalIDByUdidPeriodKey(ctx context.Context, udidFieldKey string) (string, error) {
	cacheKey := fmt.Sprintf("%s:device:info:%s", rq.serviceName, udidFieldKey)
	memberGlobalID, err := rq.client.Get(ctx, cacheKey).Result()
	if err == redis.Nil {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return memberGlobalID, nil
}

// taskHashTag 让同一个 taskCode 的 queue、processing、batch Key 位于 Redis Cluster 同一个 Slot。
// taskCode 不应包含花括号；如允许任意字符，建议在业务入口限制或编码 taskCode。
func (rq *RedisQueue) taskHashTag(taskCode string) string {
	return "{" + taskCode + "}"
}

func (rq *RedisQueue) queueKey(prefix, taskCode string) string {
	return fmt.Sprintf("%s:%s:queue", prefix, rq.taskHashTag(taskCode))
}

func (rq *RedisQueue) GetTaskQueueKeyPrefix(operatorCode string) string {
	return fmt.Sprintf("%s:%s:%s", constants.RedisPrefixTask, rq.serviceName, operatorCode)
}

func (rq *RedisQueue) GetPayoutQueueKeyPrefix(operatorCode string) string {
	return fmt.Sprintf("%s:%s:%s", constants.RedisPrefixPayout, rq.serviceName, operatorCode)
}

func (rq *RedisQueue) GetTaskRetryQueueKeyPrefix(operatorCode string) string {
	return fmt.Sprintf("%s:%s:%s", constants.RedisPrefixTaskRetry, rq.serviceName, operatorCode)
}

func (rq *RedisQueue) GetPayoutRetryQueueKeyPrefix(operatorCode string) string {
	return fmt.Sprintf("%s:%s:%s", constants.RedisPrefixPayoutRetry, rq.serviceName, operatorCode)
}

// GetTaskRetryQueueKey 获取任务重试队列的完整 key
func (rq *RedisQueue) GetTaskRetryQueueKey(operatorCode, taskCode string) string {
	return rq.queueKey(rq.GetTaskRetryQueueKeyPrefix(operatorCode), taskCode)
}

// GetPayoutRetryQueueKey 获取派发重试队列的完整 key
func (rq *RedisQueue) GetPayoutRetryQueueKey(operatorCode, taskCode string) string {
	return rq.queueKey(rq.GetPayoutRetryQueueKeyPrefix(operatorCode), taskCode)
}

// ========== 新批次系统相关的 Key 生成方法 ==========

// GetBatchDataKey 获取批次数据存储的 Redis Hash Key
// 简化设计：格式 prefix:serviceName:timeWindow（不使用序号）
func (rq *RedisQueue) GetBatchDataKey(prefix string, batchID string) string {
	return fmt.Sprintf("%s:%s:%s", prefix, rq.serviceName, batchID)
}

// GetBatchLockKey 获取批次锁的 Redis Key
// 格式: task:lock:prefix:serviceName:timeWindow
func (rq *RedisQueue) GetBatchLockKey(prefix string, batchID string) string {
	return fmt.Sprintf("task:lock:%s:%s:%s", prefix, rq.serviceName, batchID)
}

// GetBatchTypePrefix 根据类型获取对应的前缀
// types: "task", "payout", "taskretry", "payoutretry"
func GetBatchTypePrefix(batchType string) string {
	switch batchType {
	case "task":
		return constants.RedisPrefixTask
	case "payout":
		return constants.RedisPrefixPayout
	case "taskretry":
		return constants.RedisPrefixTaskRetry
	case "payoutretry":
		return constants.RedisPrefixPayoutRetry
	default:
		return batchType
	}
}
