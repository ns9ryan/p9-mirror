package queue

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xkafka/payload"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/membertaskreward"
	"oa.98ent.com/p9/operator-activity/task/constants"
	"oa.98ent.com/p9/operator-activity/task/types"
	"oa.98ent.com/p9/operator-activity/task/utils"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/member"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
	walletmemberservice "oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/client/memberwallet"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/rewardpb"
)

// 最大并发数
const MaxConcurrency = 10

// 启动时间
var bootTime = time.Now()

// BatchProcessor 批次处理器
// 负责扫描、认领、处理和清理批次
type BatchProcessor struct {
	redisQueue        *RedisQueue
	db                *ent.Client
	memberWalletRpc   walletmemberservice.MemberWallet
	operatorMemberRpc member.Member
	instanceID        string
	logx.Logger
}

// NewBatchProcessor 创建新的批次处理器
func NewBatchProcessor(ctx context.Context, redisQueue *RedisQueue, db *ent.Client, memberWalletRpc walletmemberservice.MemberWallet, operatorMemberRpc member.Member) *BatchProcessor {
	instanceID := utils.GenerateInstanceID()
	return &BatchProcessor{
		redisQueue:        redisQueue,
		db:                db,
		instanceID:        instanceID,
		memberWalletRpc:   memberWalletRpc,
		operatorMemberRpc: operatorMemberRpc,
		Logger:            logx.WithContext(ctx),
	}
}

// ProcessBatchQueue 处理单个批次队列
func (bp *BatchProcessor) ProcessBatchQueue(ctx context.Context, batchDataKey string, batchType string, processFunc func(context.Context, []*types.Event) (successEventFields []string, failedEvents []*types.Event)) error {
	bp.Debugf("[批处理器] 开始处理批次队列: key=%s, type=%s", batchDataKey, batchType)

	events, err := bp.redisQueue.ReadBatchFromRedis(ctx, batchDataKey)
	if err != nil {
		bp.Errorf("[批处理器] 读取批次失败: key=%s, err=%v", batchDataKey, err)
		return fmt.Errorf("读取批次失败: %w", err)
	}
	if len(events) == 0 {
		bp.Debugf("[批处理器] 批次为空: key=%s", batchDataKey)
		return nil
	}

	// 记录活跃批次数
	ActiveBatches.WithLabelValues(batchType).Inc()
	defer ActiveBatches.WithLabelValues(batchType).Dec()

	bp.Infof("[批处理器] 批次数据已加载: key=%s, event_count=%d, trace_ids=%s", batchDataKey, len(events), func() string {
		// 用逗号分隔拼接traceID
		traceIDs := make([]string, len(events))
		for i, event := range events {
			traceIDs[i] = event.TraceID
		}
		return strings.Join(traceIDs, ",")
	}())

	startTime := time.Now()
	successEventFields, failedEvents := processFunc(ctx, events)
	duration := time.Since(startTime)

	bp.Debugf("[批处理器] 批次处理完成: key=%s, total=%d, failed=%d, duration=%v",
		batchDataKey, len(events), len(failedEvents), duration)

	// 记录批次处理指标（只记录实际发生的结果）
	if len(successEventFields) > 0 {
		// 只在有成功事件时才记录 success
		RecordBatchProcessing(batchType, duration, "success", len(successEventFields))
	}
	if len(failedEvents) > 0 {
		// 只在有失败事件时才记录 failed
		RecordBatchProcessing(batchType, duration, "failed", len(failedEvents))
	}
	isRetryQueue := batchType == constants.RedisPrefixTaskRetry || batchType == constants.RedisPrefixPayoutRetry

	if !isRetryQueue || len(failedEvents) == 0 {
		// 情况1：普通队列 → 删除（失败事件已推送到重试队列）
		// 情况2：重试队列且无失败事件 → 删除
		//   - 要么所有事件都成功处理
		//   - 要么所有失败事件都已超出重试次数被标记为拒绝
		allEventFields := make([]string, len(events))
		for i, event := range events {
			allEventFields[i] = utils.FieldKey(event, event.PeriodKey)
		}
		err = bp.redisQueue.DeleteBatchFromRedis(ctx, batchDataKey, allEventFields)
		if err != nil {
			bp.Errorf("[批处理器] 删除批次失败: key=%s, err=%v", batchDataKey, err)
			return fmt.Errorf("删除批次失败: %w", err)
		} else {
			bp.Debugf("[批处理器] 删除批次成功: key=%s, fields=%v", batchDataKey, allEventFields)
		}
	}

	if len(failedEvents) > 0 {
		bp.Errorf("[批处理器] 处理部分失败: key=%s, failed_count=%d", batchDataKey, len(failedEvents))

		// 推送失败的事件到重试队列
		retryPrefix := bp.getRetryPrefix(batchType)
		if retryPrefix != "" {
			for _, event := range failedEvents {
				event.RetryCount++
				if err := bp.redisQueue.WriteBatchToRedis(ctx, retryPrefix, event); err != nil {
					bp.Errorf("[批处理器] 写入重试队列失败: key=%s, event=%+v, err=%v",
						batchDataKey, event, err)
				} else {
					bp.Debugf("[批处理器] 写入重试队列成功: key=%s, event=%+v", batchDataKey, event)
				}
			}
		} else {
			bp.Errorf("[批处理器] 未找到重试队列前缀: batchType=%s", batchType)
		}
	}

	bp.Debugf("[批处理器] 批次处理完毕: key=%s, 成功事件=%d，失败事件=%d",
		batchDataKey, len(successEventFields), len(failedEvents))

	return nil
}

// getRetryPrefix 根据当前批次类型，获取对应的重试队列前缀
// 普通队列 → 重试队列；重试队列 → 自己（保留在重试队列中继续处理）
func (bp *BatchProcessor) getRetryPrefix(currentPrefix string) string {
	switch currentPrefix {
	case constants.RedisPrefixTask:
		return constants.RedisPrefixTaskRetry
	case constants.RedisPrefixPayout:
		return constants.RedisPrefixPayoutRetry
	case constants.RedisPrefixTaskRetry:
		// 已在任务重试队列，继续推回重试队列（retry_count会递增）
		// 直到 processRetryTaskEvents 中达到 MaxRetry 限制才标记拒绝
		return constants.RedisPrefixTaskRetry
	case constants.RedisPrefixPayoutRetry:
		// 已在派发重试队列，继续推回重试队列（retry_count会递增）
		// 直到 processRetryPayoutEvents 中达到 MaxRetry 限制才标记拒绝
		return constants.RedisPrefixPayoutRetry
	default:
		return ""
	}
}

// ProcessTaskBatchQueue 处理任务批次队列的包装方法
func (bp *BatchProcessor) ProcessTaskBatchQueue(ctx context.Context) error {
	return bp.ScanAndProcessBatchQueueSimple(ctx, constants.RedisPrefixTask, bp.processTaskEvents)
}

// ProcessPayoutBatchQueue 处理派发批次队列的包装方法
func (bp *BatchProcessor) ProcessPayoutBatchQueue(ctx context.Context) error {
	return bp.ScanAndProcessBatchQueueSimple(ctx, constants.RedisPrefixPayout, bp.processPayoutEvents)
}

// ProcessRetryTaskBatchQueue 处理任务重试批次队列的包装方法
func (bp *BatchProcessor) ProcessRetryTaskBatchQueue(ctx context.Context) error {
	return bp.ScanAndProcessBatchQueueSimple(ctx, constants.RedisPrefixTaskRetry, bp.processRetryTaskEvents)
}

// ProcessRetryPayoutBatchQueue 处理派发重试批次队列的包装方法
func (bp *BatchProcessor) ProcessRetryPayoutBatchQueue(ctx context.Context) error {
	return bp.ScanAndProcessBatchQueueSimple(ctx, constants.RedisPrefixPayoutRetry, bp.processRetryPayoutEvents)
}

// ScanAndProcessBatchQueueSimple 简化版的扫描和处理方法
func (bp *BatchProcessor) ScanAndProcessBatchQueueSimple(ctx context.Context, prefix string, processFunc func(context.Context, []*types.Event) (successEventFields []string, failedEvents []*types.Event)) error {
	batchDataKey := bp.redisQueue.GetBatchDataKey(prefix, "queue")
	err := bp.ProcessBatchQueue(ctx, batchDataKey, prefix, processFunc)
	return err
}

// ========== 事件处理函数（这些需要与现有的业务逻辑集成）==========

// processTaskEvents 处理任务事件
// 为每个事件创建 MemberTaskReward 记录
// 如果配置为自动派发，生成派发任务到派发队列
// 使用并发处理，最大并发数为 MaxConcurrency
// 返回处理失败的事件列表
func (bp *BatchProcessor) processTaskEvents(ctx context.Context, events []*types.Event) ([]string, []*types.Event) {
	var successEventFields []string
	var failedEvents []*types.Event
	var mu sync.Mutex

	// 创建信号量，最大并发数为 MaxConcurrency
	sem := make(chan struct{}, MaxConcurrency)
	var wg sync.WaitGroup

	for _, event := range events {
		wg.Add(1)
		go func(e *types.Event) {
			defer wg.Done()

			// 获取信号量许可证
			sem <- struct{}{}
			defer func() { <-sem }()

			if err := bp.processOneTaskEvent(ctx, e); err != nil {
				bp.Errorf("[批处理器] 处理任务事件失败: kafka_id=%s, member_id=%d, traceID=%s, err=%v",
					e.KafkaID, e.MemberID, e.TraceID, err)
				mu.Lock()
				failedEvents = append(failedEvents, e)
				mu.Unlock()
			} else {
				field := utils.FieldKey(e, e.PeriodKey)
				mu.Lock()
				successEventFields = append(successEventFields, field)
				mu.Unlock()
			}
		}(event)
	}

	// 等待所有 goroutine 完成
	wg.Wait()

	failedEventFields := make([]string, len(failedEvents))
	for i, event := range failedEvents {
		failedEventFields[i] = utils.FieldKey(event, event.PeriodKey)
	}
	bp.Infof("[批处理器] 任务事件处理完毕: total=%d, 成功事件=%s, 失败事件=%s",
		len(events), utils.JSON(successEventFields), utils.JSON(failedEventFields))

	return successEventFields, failedEvents
}

// processPayoutEvents 处理派发事件
// 直接从事件中获取派发订单信息，调用钱包服务完成派发
// 使用并发处理，最大并发数为 MaxConcurrency
// 返回处理失败的事件列表
func (bp *BatchProcessor) processPayoutEvents(ctx context.Context, events []*types.Event) ([]string, []*types.Event) {
	var successEventFields []string
	var failedEvents []*types.Event
	var mu sync.Mutex

	// 创建信号量，最大并发数为 MaxConcurrency
	sem := make(chan struct{}, MaxConcurrency)
	var wg sync.WaitGroup

	for _, event := range events {
		wg.Add(1)
		go func(e *types.Event) {
			defer wg.Done()

			// 获取信号量许可证
			sem <- struct{}{}
			defer func() { <-sem }()

			// 直接从事件中构建派发任务
			payoutTask := types.PayoutTask{
				OrderNo:        e.OrderNo,
				OperatorCode:   e.OperatorCode,
				MemberID:       e.MemberID,
				MemberGlobalID: e.MemberGlobalID,
				Amount:         e.Amount,
				TaskCode:       e.TaskCode,
				RetryCount:     e.RetryCount,
				MaxRetry:       e.MaxRetry,
			}

			bp.Debugf("[批处理器] 开始派发: order_no=%s, member_id=%d, amount=%d, task_code=%s, traceID=%s",
				payoutTask.OrderNo, payoutTask.MemberID, payoutTask.Amount, payoutTask.TaskCode, e.TraceID)

			if err := bp.processOnePayoutTask(ctx, payoutTask, e.TraceID); err != nil {
				bp.Errorf("[批处理器] 处理派发事件失败: order_no=%s, traceID=%s, err=%v",
					payoutTask.OrderNo, e.TraceID, err)
				mu.Lock()
				failedEvents = append(failedEvents, e)
				mu.Unlock()
			} else {
				field := utils.FieldKey(e, e.PeriodKey)
				mu.Lock()
				successEventFields = append(successEventFields, field)
				mu.Unlock()
				bp.Debugf("[批处理器] 派发成功: order_no=%s, traceID=%s, 状态已更新为99",
					payoutTask.OrderNo, e.TraceID)
			}
		}(event)
	}

	// 等待所有 goroutine 完成
	wg.Wait()

	failedEventFields := make([]string, len(failedEvents))
	for i, event := range failedEvents {
		failedEventFields[i] = utils.FieldKey(event, event.PeriodKey)
	}
	bp.Infof("[批处理器] 派发事件处理完毕: total=%d, 成功事件=%s, 失败事件=%s",
		len(events), utils.JSON(successEventFields), utils.JSON(failedEventFields))

	return successEventFields, failedEvents
}

// processRetryTaskEvents 处理重试任务事件
// 与普通任务处理相同，但检查是否已超过最大重试次数
// 超过限制的事件会被标记为拒绝状态，不进入下一轮重试
// 使用并发处理，最大并发数为 MaxConcurrency
// 返回处理失败且仍在重试范围内的事件列表
func (bp *BatchProcessor) processRetryTaskEvents(ctx context.Context, events []*types.Event) ([]string, []*types.Event) {
	bp.Debugf("[批处理器] 处理 %d 个重试任务事件", len(events))

	var successEventFields []string
	var failedEvents []*types.Event
	var mu sync.Mutex

	// 创建信号量，最大并发数为 MaxConcurrency
	sem := make(chan struct{}, MaxConcurrency)
	var wg sync.WaitGroup

	for _, event := range events {
		wg.Add(1)
		go func(e *types.Event) {
			defer wg.Done()

			// 获取信号量许可证
			sem <- struct{}{}
			defer func() { <-sem }()

			// 检查是否已超过最大重试次数
			if e.RetryCount >= e.MaxRetry {
				bp.Errorf("[批处理器] 重试任务事件超过最大重试次数: kafka_id=%s, member_id=%d, retry_count=%d, max_retry=%d",
					e.KafkaID, e.MemberID, e.RetryCount, e.MaxRetry)
				// 打印详细event
				bp.Errorf("[批处理器] 详细事件信息: %+v", e)
				status := constants.TaskStatusRejected
				taskConfig, err := bp.redisQueue.GetTaskConfig(ctx, e.OperatorCode, e.TaskCode)
				if err != nil {
					bp.Errorf("获取任务配置失败: operator_code=%s, task_code=%s, err=%v", e.OperatorCode, e.TaskCode, err)
					// 将事件标记为失败，加入失败列表
					mu.Lock()
					failedEvents = append(failedEvents, e)
					mu.Unlock()
					return
				}
				periodKey := e.PeriodKey
				rejectReason := fmt.Sprintf("任务重试次数超过最大限制: %d/%d", e.RetryCount, e.MaxRetry)
				// 先尝试更新
				affectedRows, err := bp.db.MemberTaskReward.Update().
					Where(
						membertaskreward.OperatorCodeEQ(e.OperatorCode),
						membertaskreward.MemberIDEQ(e.MemberID),
						membertaskreward.TaskCodeEQ(e.TaskCode),
						membertaskreward.PeriodKeyEQ(periodKey),
						membertaskreward.StatusNotIn(constants.TaskStatusDispatched),
					).
					SetStatus(status).
					SetRejectReason(rejectReason).
					Save(ctx)

				if err != nil {
					bp.Errorf("更新任务进度状态失败: operator_code=%s, member_id=%d, task_code=%s, period_key=%s, err=%v",
						e.OperatorCode, e.MemberID, e.TaskCode, periodKey, err)
					Alert(fmt.Sprintf("[批处理器] 更新任务进度状态失败: operator_code=%s, member_id=%d, task_code=%s, period_key=%s, err=%v",
						e.OperatorCode, e.MemberID, e.TaskCode, periodKey, err))
					return
				}

				// 如果没有更新任何记录，则创建新记录
				if affectedRows == 0 {
					orderNo := utils.RandomStr()
					_, err := bp.db.MemberTaskReward.Create().
						SetMemberGlobalID(e.MemberGlobalID).
						SetKafkaID(e.KafkaID).
						SetOperatorCode(e.OperatorCode).
						SetOrderNo(orderNo).
						SetMemberID(e.MemberID).
						SetCategory(taskConfig.Category).
						SetPeriodKey(periodKey).
						SetTaskCode(taskConfig.TaskCode).
						SetStatus(status).
						SetPayoutMode(taskConfig.PayoutMode).
						SetAmount(taskConfig.RewardAmount).
						SetRejectReason(rejectReason).
						Save(ctx)

					if err != nil {
						bp.Errorf("创建任务进度记录失败: kafka_id=%s, task_code=%s, err=%v", e.KafkaID, e.TaskCode, err)
						Alert(fmt.Sprintf("[批处理器] 创建任务进度记录失败: kafka_id=%s, task_code=%s, err=%v", e.KafkaID, e.TaskCode, err))
						return
					}

					bp.Infof("创建任务进度记录: kafka_id=%s, task_code=%s, status=%d",
						e.KafkaID, e.TaskCode, status)
				}

				field := utils.FieldKey(e, e.PeriodKey)
				mu.Lock()
				successEventFields = append(successEventFields, field)
				mu.Unlock()
				bp.Infof("更新任务进度状态成功: kafka_id=%s, member_id=%d, task_code=%s, status=%d",
					e.KafkaID, e.MemberID, e.TaskCode, status)
				return
			}

			// 尝试处理任务事件
			if err := bp.processOneTaskEvent(ctx, e); err != nil {
				bp.Errorf("[批处理器] 处理重试任务事件失败: kafka_id=%s, member_id=%d, retry_count=%d, err=%v",
					e.KafkaID, e.MemberID, e.RetryCount, err)
				mu.Lock()
				failedEvents = append(failedEvents, e)
				mu.Unlock()
			} else {
				field := utils.FieldKey(e, e.PeriodKey)
				mu.Lock()
				successEventFields = append(successEventFields, field)
				mu.Unlock()
			}
		}(event)
	}

	// 等待所有 goroutine 完成
	wg.Wait()

	failedEventFields := make([]string, len(failedEvents))
	for i, event := range failedEvents {
		failedEventFields[i] = utils.FieldKey(event, event.PeriodKey)
	}
	bp.Infof("[批处理器] 重试任务事件处理完毕: total=%d, 成功事件=%s, 失败事件=%s",
		len(events), utils.JSON(successEventFields), utils.JSON(failedEventFields))

	return successEventFields, failedEvents
}

// processRetryPayoutEvents 处理重试派发事件
// 直接从事件中获取派发订单信息，检查重试次数后调用钱包服务
// 超过限制的派发订单会被标记为派发拒绝状态
// 使用并发处理，最大并发数为 MaxConcurrency
// 返回处理失败且仍在重试范围内的事件列表
func (bp *BatchProcessor) processRetryPayoutEvents(ctx context.Context, events []*types.Event) ([]string, []*types.Event) {
	bp.Debugf("[批处理器] 处理 %d 个重试派发事件", len(events))

	var failedEvents []*types.Event
	var successEventFields []string
	var mu sync.Mutex

	// 创建信号量，最大并发数为 MaxConcurrency
	sem := make(chan struct{}, MaxConcurrency)
	var wg sync.WaitGroup

	for _, event := range events {
		wg.Add(1)
		go func(e *types.Event) {
			defer wg.Done()

			// 获取信号量许可证
			sem <- struct{}{}
			defer func() { <-sem }()

			// 检查是否已超过最大重试次数
			if e.RetryCount >= e.MaxRetry {
				bp.Errorf("[批处理器] 重试派发事件超过最大重试次数: order_no=%s, retry_count=%d, max_retry=%d",
					e.OrderNo, e.RetryCount, e.MaxRetry)
				// 打印详细event
				bp.Errorf("[批处理器] 详细事件信息: %+v", e)
				// 更新订单状态为派发拒绝，打印更新数量
				if affectedRows, err := bp.db.MemberTaskReward.Update().
					Where(
						membertaskreward.OrderNoEQ(e.OrderNo),
						membertaskreward.StatusNotIn(constants.TaskStatusDispatched),
					).
					SetStatus(constants.TaskStatusDispatchRejected).
					SetRejectReason(fmt.Sprintf("派发重试次数超过最大限制: %d/%d", e.RetryCount, e.MaxRetry)).
					Save(ctx); err != nil {
					bp.Errorf("[批处理器] 更新订单状态为拒绝失败: order_no=%s, err=%v",
						e.OrderNo, err)
					Alert(fmt.Sprintf("[批处理器] 更新订单状态为拒绝失败: order_no=%s, err=%v", e.OrderNo, err))
				} else {
					bp.Infof("[批处理器] 更新订单状态为拒绝成功: order_no=%s, affected_rows=%d",
						e.OrderNo, affectedRows)
				}
				// 标记为拒绝状态，不作为失败事件返回（因为已无法恢复）
				return
			}

			taskCode := constants.EventTypeToTaskCode[e.EventType]

			// 直接从事件中构建派发任务
			payoutTask := types.PayoutTask{
				OrderNo:        e.OrderNo,
				OperatorCode:   e.OperatorCode,
				MemberGlobalID: e.MemberGlobalID,
				MemberID:       e.MemberID,
				Amount:         e.Amount,
				TaskCode:       taskCode,
				RetryCount:     e.RetryCount,
				MaxRetry:       e.MaxRetry,
			}

			// 尝试派发
			if err := bp.processOnePayoutTask(ctx, payoutTask, e.TraceID); err != nil {
				bp.Errorf("[批处理器] 处理重试派发事件失败: order_no=%s, retry_count=%d, traceID=%s, err=%v",
					payoutTask.OrderNo, payoutTask.RetryCount, e.TraceID, err)
				mu.Lock()
				failedEvents = append(failedEvents, e)
				mu.Unlock()
			} else {
				field := utils.FieldKey(e, e.PeriodKey)
				mu.Lock()
				successEventFields = append(successEventFields, field)
				mu.Unlock()
			}
		}(event)
	}

	// 等待所有 goroutine 完成
	wg.Wait()

	failedEventFields := make([]string, len(failedEvents))
	for i, event := range failedEvents {
		failedEventFields[i] = utils.FieldKey(event, event.PeriodKey)
	}
	bp.Infof("[批处理器] 重试派发事件处理完毕: total=%d, 成功事件=%s, 失败事件=%s",
		len(events), utils.JSON(successEventFields), utils.JSON(failedEventFields))

	return successEventFields, failedEvents
}

// ========== 事件处理辅助函数 ==========

// processOneTaskEvent 处理单个任务事件
// 创建 MemberTaskReward 记录，如果自动派发则生成派发任务到派发队列
func (bp *BatchProcessor) processOneTaskEvent(ctx context.Context, event *types.Event) error {
	startTime := time.Now()
	bp.Debugf("[批处理器] 处理任务事件: kafka_id=%s, member_id=%d, period_key=%s, traceID=%s",
		event.KafkaID, event.MemberID, event.PeriodKey, event.TraceID)

	// 获取任务配置
	taskConfig, err := bp.redisQueue.GetTaskConfig(ctx, event.OperatorCode, event.TaskCode)
	if err != nil {
		bp.Errorf("[批处理器] 获取任务配置失败: err=%v", err)
		RecordEventProcessing("task", time.Since(startTime), "failed")
		return err
	}
	// 获取全局任务配置
	taskGlobalConfig, err := bp.redisQueue.GetTaskGlobalConfig(ctx, event.OperatorCode)
	if err != nil {
		bp.Errorf("[批处理器] 获取全局任务配置失败: err=%v", err)
		RecordEventProcessing("task", time.Since(startTime), "failed")
		return err
	}

	// 确定初始状态
	initialStatus := constants.TaskStatusPendingDispatch
	if taskConfig.PayoutMode == constants.PayoutModeManual {
		initialStatus = constants.TaskStatusPendingClaim
	}
	// 是否需要设置设备信息
	isSetDeviceInfo := false
	// 如果任务被全局配置拦截，记录拒绝原因
	rejectReason := ""
	// 全局配置启用时，进行各类限制检查
	if taskGlobalConfig.Status == constants.TaskGlobalConfigStatusEnabled {
		// 同设备号限领取一次
		if taskGlobalConfig.LimitDevice {
			udidFieldKey := utils.FieldKeyByUdid(event, event.PeriodKey)
			globalMemberID, err := bp.redisQueue.GetMemberGlobalIDByUdidPeriodKey(ctx, udidFieldKey)
			if err != nil {
				bp.Errorf("[批处理器] 获取设备信息失败: member_id=%d, operator_code=%s, err=%v",
					event.MemberID, event.OperatorCode, err)
				RecordEventProcessing("task", time.Since(startTime), "failed")
				return err
			}
			if globalMemberID != "" {
				initialStatus = constants.TaskStatusIntercepted
				rejectReason = fmt.Sprintf("设备已被使用: global_member_id=%s", globalMemberID)
			} else {
				// 在数据库插入完成后设置设备信息
				isSetDeviceInfo = true
			}
		}

		// 客户端设备类型限制
		if initialStatus != constants.TaskStatusIntercepted {
			if len(taskGlobalConfig.ClientTypes) > 0 {
				clientTypeAllowed := false
				for _, ct := range taskGlobalConfig.ClientTypes {
					if utils.DeviceTypeToString(ct) == payload.ParseDeviceType(event.DeviceType) {
						clientTypeAllowed = true
						break
					}
				}
				if !clientTypeAllowed {
					initialStatus = constants.TaskStatusIntercepted
					rejectReason = fmt.Sprintf("客户端设备类型不允许: device_type=%s", event.DeviceType)
				}
			}
		}

		// 层级限制
		if initialStatus != constants.TaskStatusIntercepted {
			// 转换 ent.TaskGlobalConfig 到 proto TaskGlobalConfig
			protoConfig := &memberpb.TaskGlobalConfig{
				AutoLevelIds:     taskGlobalConfig.AutoLevelIds,
				FixedLevelIds:    taskGlobalConfig.FixedLevelIds,
				TurnoverMultiple: int32(taskGlobalConfig.TurnoverMultiple),
				ClientTypes:      taskGlobalConfig.ClientTypes,
				LimitDevice:      taskGlobalConfig.LimitDevice,
			}

			// 调用 CRM RPC 检查会员是否符合配置条件
			checkReq := &memberpb.CheckMemberTaskGlobalConfigReq{
				MemberId:     event.MemberID,
				OperatorCode: event.OperatorCode,
				Config:       protoConfig,
			}

			// 添加厅身份认证信息到上下文
			rpcCtx := ctxdata.WithOperatorCode(ctx, event.OperatorCode)
			checkResp, err := bp.operatorMemberRpc.CheckMemberTaskGlobalConfig(rpcCtx, checkReq)
			if err != nil {
				bp.Errorf("[批处理器] 调用CRM检查会员是否符合配置失败: member_id=%d, operator_code=%s, err=%v",
					event.MemberID, event.OperatorCode, err)
				RecordEventProcessing("task", time.Since(startTime), "failed")
				return err
			}

			// 如果会员不符合配置条件，拒绝任务
			if !checkResp.IsEligible {
				bp.Infof("[批处理器] 会员不符合全局任务配置: member_id=%d, operator_code=%s, reason=%s",
					event.MemberID, event.OperatorCode, checkResp.Reason)
				initialStatus = constants.TaskStatusIntercepted
				rejectReason = checkResp.Reason
			}
		}
	} else {
		// 全局任务配置未启用，拒绝任务
		initialStatus = constants.TaskStatusIntercepted
		rejectReason = "任务配置未启用"
	}

	// 生成随机订单号
	orderNo := utils.RandomStr()
	if orderNo == "" {
		RecordEventProcessing("task", time.Since(startTime), "failed")
		return fmt.Errorf("生成订单号失败")
	}

	// 创建奖励订单
	cr := bp.db.MemberTaskReward.Create().
		SetKafkaID(event.KafkaID).
		SetOperatorCode(event.OperatorCode).
		SetOrderNo(orderNo).
		SetMemberGlobalID(event.MemberGlobalID).
		SetMemberID(event.MemberID).
		SetCategory(taskConfig.Category).
		SetPeriodKey(event.PeriodKey).
		SetTaskCode(taskConfig.TaskCode).
		SetStatus(initialStatus).
		SetPayoutMode(taskConfig.PayoutMode).
		SetAmount(taskConfig.RewardAmount)
	if rejectReason != "" {
		cr.SetRejectReason(rejectReason)
	}
	rewardOrder, err := cr.Save(ctx)
	if err != nil {
		// 如果是唯一键冲突，查询已有订单并根据状态处理
		if ent.IsConstraintError(err) {
			bp.Infof("[批处理器] 周期键冲突: operator_code=%s, member_id=%d, task_code=%s, period_key=%s, kafka_id=%s",
				event.OperatorCode, event.MemberID, taskConfig.TaskCode, event.PeriodKey, event.KafkaID)
			// 如果是刚刚启动一分钟内，执行检查派发逻辑，否则直接返回nil
			if time.Since(bootTime) > time.Minute {
				RecordEventProcessing("task", time.Since(startTime), "success") // 重复不算失败
				RecordDuplicatePeriodKey("task")                                // 记录重复数据
				return nil
			}
			bp.Infof("[批处理器] 启动时间未超过一分钟，继续检查已有订单: %s", time.Since(bootTime).String())
			// 根据 operator_code + member_id + task_code + period_key 查询已有订单
			existingReward, err := bp.db.MemberTaskReward.Query().
				Where(
					membertaskreward.OperatorCode(event.OperatorCode),
					membertaskreward.MemberID(event.MemberID),
					membertaskreward.TaskCode(taskConfig.TaskCode),
					membertaskreward.PeriodKey(event.PeriodKey),
				).
				Only(ctx)

			if err != nil {
				bp.Errorf("[批处理器] 查询已有订单失败: operator_code=%s, member_id=%d, task_code=%s, period_key=%s, kafka_id=%s, err=%v",
					event.OperatorCode, event.MemberID, taskConfig.TaskCode, event.PeriodKey, event.KafkaID, err)
				RecordEventProcessing("task", time.Since(startTime), "failed")
				return fmt.Errorf("查询已有订单失败: %w", err)
			}

			bp.Infof("[批处理器] 已有订单状态: order_no=%s, status=%d, trace_id=%s",
				existingReward.OrderNo, existingReward.Status, event.TraceID)

			// 如果订单状态是待派发，重新生成派发事件
			if existingReward.Status == constants.TaskStatusPendingDispatch {
				bp.Infof("[批处理器] 订单状态为待派发，重新生成派发事件: order_no=%s, trace_id=%s",
					existingReward.OrderNo, event.TraceID)
				if err := bp.enqueuePayoutEvent(ctx, existingReward, event); err != nil {
					bp.Errorf("[批处理器] 写入派发事件到redis失败: order_no=%s, err=%v", existingReward.OrderNo, err)
					return fmt.Errorf("写入派发事件失败: %w", err)
				}

				bp.Debugf("[批处理器] 派发事件已重新写入redis: order_no=%s, task_code=%s",
					existingReward.OrderNo, taskConfig.TaskCode)
			} else {
				// 如果是手动领取或已经派发等其他状态，不需要重新生成派发事件
				bp.Infof("[批处理器] 订单状态为%d（非待派发），不需要重新生成派发事件: order_no=%s, trace_id=%s",
					existingReward.Status, existingReward.OrderNo, event.TraceID)
			}

			RecordEventProcessing("task", time.Since(startTime), "success") // 重复不算失败
			RecordDuplicatePeriodKey("task")                                // 记录重复数据
			return nil
		}
		bp.Errorf("[批处理器] 创建奖励订单失败: kafka_id=%s, err=%v", event.KafkaID, err)
		RecordEventProcessing("task", time.Since(startTime), "failed")
		return fmt.Errorf("创建奖励订单失败: %w", err)
	}

	// 记录实际入库的数据
	RecordStoredSuccessfully("task")
	RecordEventProcessing("task", time.Since(startTime), "success")

	bp.Debugf("[批处理器] 奖励订单已创建: kafka_id=%s, trace_id=%s, order_no=%s, status=%d",
		event.KafkaID, event.TraceID, orderNo, initialStatus)

	// 如果状态为待派发，则生成派发事件到派发队列
	if rewardOrder.Status == constants.TaskStatusPendingDispatch {
		if err := bp.enqueuePayoutEvent(ctx, rewardOrder, event); err != nil {
			bp.Errorf("[批处理器] 写入派发事件到redis失败: order_no=%s, err=%v", orderNo, err)
			return fmt.Errorf("写入派发事件失败: %w", err)
		}

		bp.Debugf("[批处理器] 派发事件已写入redis: order_no=%s, task_code=%s",
			orderNo, taskConfig.TaskCode)
	}
	if isSetDeviceInfo {
		udidFieldKey := utils.FieldKeyByUdid(event, event.PeriodKey)
		err := bp.redisQueue.SetMemberGlobalIDByUdidPeriodKey(ctx, udidFieldKey, event.MemberGlobalID, taskConfig.Category)
		if err != nil {
			bp.Errorf("[批处理器] 设置设备信息失败: member_id=%d, operator_code=%s, err=%v",
				event.MemberID, event.OperatorCode, err)
			RecordEventProcessing("task", time.Since(startTime), "failed")
			return err
		}
	}

	return nil
}

func (bp *BatchProcessor) enqueuePayoutEvent(
	ctx context.Context,
	order *ent.MemberTaskReward,
	event *types.Event,
) error {
	payoutEvent := &types.Event{
		MemberGlobalID: event.MemberGlobalID,
		EventType:      event.EventType,
		OperatorCode:   order.OperatorCode,
		MemberID:       order.MemberID,
		TaskCode:       order.TaskCode,
		Amount:         order.Amount,
		OrderNo:        order.OrderNo,
		PeriodKey:      order.PeriodKey,
		KafkaID:        event.KafkaID,
		TraceID:        event.TraceID,
		OccurredAt:     event.OccurredAt,
		RetryCount:     0,
		MaxRetry:       constants.MaxPayoutRetries,
	}

	return bp.redisQueue.DispatchPayoutEventToBatch(ctx, payoutEvent)
}

// processOnePayoutTask 处理单个派发任务
// 调用钱包服务 TaskReward 完成派发，成功则更新订单状态
func (bp *BatchProcessor) processOnePayoutTask(ctx context.Context, task types.PayoutTask, traceID string) error {
	startTime := time.Now()
	bp.Debugf("[批处理器] 处理派发任务: order_no=%s, member_id=%d, amount=%d, traceID=%s",
		task.OrderNo, task.MemberID, task.Amount, traceID)

	// 获取全局任务配置
	globalConfig, err := bp.redisQueue.GetTaskGlobalConfig(ctx, task.OperatorCode)
	if err != nil {
		bp.Errorf("[批处理器] 获取全局任务配置失败: operator_code=%s, err=%v", task.OperatorCode, err)
		return fmt.Errorf("获取全局任务配置失败: %w", err)
	}
	if globalConfig == nil {
		bp.Errorf("[批处理器] 全局任务配置不存在: operator_code=%s", task.OperatorCode)
		return fmt.Errorf("全局任务配置不存在")
	}
	walletTransactionID := uuid.New().String()
	// 调用钱包服务进行派发
	taskRewardReq := &rewardpb.TaskRewardRequest{
		MemberGlobalId: task.MemberGlobalID,
		OperationId:    walletTransactionID,
		TaskOrderNo:    task.OrderNo,
		CurrencyCode:   globalConfig.CurrencyCode,
		Amount:         task.Amount,
	}

	// 添加厅身份认证信息到上下文
	ctx = ctxdata.WithOperatorCode(ctx, task.OperatorCode)
	_, err = bp.memberWalletRpc.TaskReward(ctx, taskRewardReq)
	if err != nil {
		bp.Errorf("[批处理器] 派发RPC调用失败: taskRewardReq=%s, err=%v", utils.JSON(taskRewardReq), err)
		RecordEventProcessing("payout", time.Since(startTime), "failed")
		RecordPayoutAttempt("failed", task.RetryCount+1)
		return fmt.Errorf("派发RPC调用失败: %w", err)
	}

	bp.Debugf("[批处理器] 派发成功: order_no=%s, traceID=%s",
		task.OrderNo, traceID)

	// 派发成功，更新订单状态为已派发
	if err := bp.db.MemberTaskReward.Update().
		Where(
			membertaskreward.OrderNoEQ(task.OrderNo),
		).
		SetStatus(constants.TaskStatusDispatched).
		// SetWalletID(payoutResp.WalletID).
		SetWalletTransactionID(walletTransactionID).
		Exec(ctx); err != nil {
		bp.Errorf("[批处理器] 更新订单状态失败: order_no=%s, traceID=%s, err=%v", task.OrderNo, traceID, err)
		RecordEventProcessing("payout", time.Since(startTime), "failed")
		return fmt.Errorf("更新订单状态失败: %w", err)
	}

	bp.Debugf("[批处理器] 订单状态已更新为已派发: order_no=%s, traceID=%s", task.OrderNo, traceID)
	RecordStoredSuccessfully("payout") // 记录派发成功（实际入库）
	RecordEventProcessing("payout", time.Since(startTime), "success")
	RecordPayoutAttempt("success", task.RetryCount+1)
	return nil
}

// 报警处理函数
func Alert(message string) {
	logx.Errorf("========================================")
	logx.Errorf("报警: %s", message)
	logx.Errorf("========================================")
	// 这里可以添加实际的报警逻辑，例如发送邮件、钉钉通知等
}
