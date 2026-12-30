package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/sync/errgroup"

	"oa.98ent.com/p9/operator-game-order/service/game_order/consumer/internal/config"
)

const resumeCheckInterval = 20 * time.Millisecond // 低水位检查间隔

// pollClient 定义 Kafka 消息拉取与分区控制接口
type pollClient interface {
	// PollRecords 拉取 Kafka 消息并限制本轮所有分区的消息总数
	PollRecords(context.Context, int) kgo.Fetches

	// PauseFetchPartitions 暂停指定分区的消息拉取并返回全部已暂停分区
	PauseFetchPartitions(map[string][]int32) map[string][]int32

	// ResumeFetchPartitions 恢复指定分区的消息拉取
	ResumeFetchPartitions(map[string][]int32)
}

// 编译时检查 *kgo.Client 是否实现 pollClient 接口
var _ pollClient = (*kgo.Client)(nil)

// ==================== 消息拉取与分发 ====================

// runDispatcher 启动 Kafka 消息拉取和各分区的顺序处理任务
// Context 取消表示强制停止, 持久化回调由调用方提供
func runDispatcher(ctx context.Context, client pollClient, c config.Config, persist func(context.Context, int32, []OrderRecord) error) error {
	// 检查上下文及消费配置
	if err := ctx.Err(); err != nil {
		return err
	}

	if err := c.Validate(); err != nil {
		return err
	}

	topic := c.KafkaConf.Topic              // 订单事件 Topic
	count := c.KafkaConf.ExpectedPartitions // Topic 预期分区数

	// 校验分区调度所需的参数
	if client == nil || persist == nil || topic == "" || count <= 0 {
		return errors.New("game order consumer: invalid dispatcher")
	}

	conf := c.ConsumerConf // 订单事件消费配置

	// 计算分区队列暂停和恢复拉取的消息数量
	pauseAt, resumeAt := conf.QueueWatermarks()

	dbSlots := make(chan struct{}, conf.MaxConcurrentTransactions) // 所有分区共享的数据库事务并发名额
	queues := make([]partitionQueue, count)                        // 各分区独立的消息队列

	// 创建任务组, 有任务返回错误时通知其余任务退出
	group, ctx := errgroup.WithContext(ctx)

	// 各分区独立处理消息并共享数据库事务并发名额
	for i := range queues {
		// 初始化当前分区的消息队列
		queues[i] = partitionQueue{
			client:  client,                                     // 共享 Kafka 客户端
			target:  map[string][]int32{topic: {int32(i)}},      // 当前 Topic 和分区
			records: make(chan *kgo.Record, conf.QueueCapacity), // 当前分区的有界队列
		}
		q := &queues[i] // 当前分区队列指针

		// 创建当前分区的消息处理器
		worker := partitionWorker{
			// 分区信息
			topic:     topic,    // Kafka Topic
			partition: int32(i), // Kafka 分区编号

			// 批量消费配置
			batchSize: conf.BatchSize, // 每批最大消息数量
			batchWait: conf.BatchWait, // 每批最大组批等待时间

			// 持久化控制
			dbSlots: dbSlots, // 所有分区共享的数据库事务并发名额

			// 业务处理
			persist: persist,        // 持久化订单事件及消费进度
			pause:   q.pauseInvalid, // 记录非法事件并暂停当前分区
		}

		// 启动独立的 Goroutine 顺序处理当前分区的消息
		group.Go(func() error {
			return worker.run(ctx, q.records)
		})
	}

	// 全部分区暂停时 Poll 可能一直阻塞, 低水位检查独立运行
	group.Go(func() error {
		ticker := time.NewTicker(resumeCheckInterval) // 低水位检查定时器
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return ctx.Err()

			case <-ticker.C:
				// 检查各分区队列水位并恢复符合条件的分区拉取
				for i := range queues {
					queues[i].resumeIfReady(resumeAt)
				}
			}
		}
	})

	// 统一拉取 Kafka 消息并按分区分发
	group.Go(func() error {
		for ctx.Err() == nil {
			// 拉取 Kafka 消息并限制本轮所有分区的消息总数
			fetches := client.PollRecords(ctx, conf.MaxPollRecords)

			// Poll 等待期间 Context 可能被取消, 分发消息前需要再次检查
			if err := ctx.Err(); err != nil {
				return err
			}

			// 按分区顺序分发消息并检查暂停水位
			if err := dispatchRecords(fetches, topic, queues, pauseAt); err != nil {
				return err
			}
		}

		return ctx.Err()
	})

	// 等待全部任务退出并返回首个错误
	return group.Wait()
}

// dispatchRecords 检查本轮拉取错误并按原顺序分发消息
func dispatchRecords(fetches kgo.Fetches, topic string, queues []partitionQueue, pauseAt int) error {
	// 拉取异常时停止消费, 重启后从 PostgreSQL 消费进度恢复
	if errs := fetches.Errors(); len(errs) > 0 {
		e := errs[0] // 首个 Kafka 拉取错误

		return fmt.Errorf("poll game order records: topic=%s partition=%d: %w", e.Topic, e.Partition, e.Err)
	}

	// 遍历本轮拉取的全部消息
	for record := range fetches.RecordsAll() {
		// 检查消息是否为空
		if record == nil {
			return errors.New("game order consumer: nil Kafka record")
		}

		// 校验消息所属 Topic 和分区编号
		if record.Topic != topic || record.Partition < 0 || int(record.Partition) >= len(queues) {
			return fmt.Errorf(
				"unexpected game order record: topic=%s partition=%d offset=%d",
				record.Topic,
				record.Partition,
				record.Offset,
			)
		}

		// 按 Kafka 返回顺序写入对应分区队列
		if err := queues[record.Partition].enqueue(record, pauseAt); err != nil {
			return err
		}
	}

	return nil
}

// ==================== 分区队列与暂停控制 ====================

// partitionQueue 负责单个分区的消息入队及暂停恢复控制
type partitionQueue struct {
	// 分区队列
	client  pollClient         // 共享 Kafka 客户端
	target  map[string][]int32 // 当前 Topic 和分区
	records chan *kgo.Record   // 当前分区的有界队列

	// 暂停控制
	mu              sync.Mutex // 保护入队和暂停状态
	hasBackpressure bool       // 是否处于背压暂停状态
	hasFault        bool       // 是否处于故障暂停状态
}

// enqueue 将消息写入当前分区队列并检查暂停水位
// 达到高水位后仍接收本轮已拉取的剩余消息
func (q *partitionQueue) enqueue(record *kgo.Record, pauseAt int) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	// 故障分区停止接收消息, 非法事件及后续消息留待重启重放
	if q.hasFault {
		return nil
	}

	// 非阻塞写入当前分区队列, 避免慢分区阻塞其他分区
	select {
	case q.records <- record:

	default:
		// 配置已为整轮 Poll 预留空间, 队满说明调度约束被破坏
		return fmt.Errorf(
			"game order queue full: topic=%s partition=%d offset=%d",
			record.Topic,
			record.Partition,
			record.Offset,
		)
	}

	// 首次达到高水位时暂停当前分区后续拉取
	if !q.hasBackpressure && len(q.records) >= pauseAt {
		q.hasBackpressure = true
		q.client.PauseFetchPartitions(q.target)
	}

	return nil
}

// resumeIfReady 在满足条件时恢复当前分区的消息拉取
func (q *partitionQueue) resumeIfReady(resumeAt int) {
	q.mu.Lock()
	defer q.mu.Unlock()

	// 仅允许无故障且队列已降至低水位的背压分区恢复拉取
	if q.hasFault || !q.hasBackpressure || len(q.records) > resumeAt {
		return
	}

	// 解除背压暂停并恢复当前分区的消息拉取
	q.hasBackpressure = false
	q.client.ResumeFetchPartitions(q.target)
}

// pauseInvalid 记录非法事件并立即暂停当前分区的消息拉取和分发
// 故障暂停只能在修复问题并重启 Consumer 后解除
func (q *partitionQueue) pauseInvalid(record *kgo.Record, cause error) {
	q.mu.Lock()

	// 标记当前分区故障, 禁止自动恢复拉取
	q.hasFault = true

	// 已因背压暂停的分区无需重复调用暂停接口
	if !q.hasBackpressure {
		q.client.PauseFetchPartitions(q.target)
	}

	q.mu.Unlock()

	// 尝试从非法事件中提取请求 ID, 不输出原始消息
	var trace struct {
		RequestID uuid.UUID `json:"request_id"` // 本次 RPC 请求 ID
	}

	requestID := "unknown"
	if err := json.Unmarshal(record.Value, &trace); err == nil && trace.RequestID != uuid.Nil {
		requestID = trace.RequestID.String()
	}

	// 记录非法事件的定位信息及错误原因
	logx.Errorf(
		"invalid game order event: topic=%s partition=%d offset=%d request_id=%s err=%v",
		record.Topic,
		record.Partition,
		record.Offset,
		requestID,
		cause,
	)
}
