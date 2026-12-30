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

const (
	resumeCheckInterval = 20 * time.Millisecond // 低水位检查间隔
	drainTimeout        = 4 * time.Second       // 优雅关闭时等待分区处理剩余消息的时限
)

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

// persistFunc 批量持久化指定分区的订单事件及消费进度
type persistFunc func(context.Context, int32, []OrderRecord) error

// ==================== 消息拉取与分发 ====================

// runDispatcher 启动 Kafka 消息拉取和各分区的顺序处理任务
// stop 用于优雅关闭, ctx 用于强制取消
func runDispatcher(ctx context.Context, stop <-chan struct{}, client pollClient, c config.Config, persist persistFunc) error {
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

	// 启动前已收到停机信号时直接退出
	select {
	case <-stop:
		return nil
	default:
	}

	conf := c.ConsumerConf // 订单事件消费配置

	// 计算分区队列暂停和恢复拉取的消息数量
	pauseAt, resumeAt := conf.QueueWatermarks()

	// 创建消息拉取和分区处理共用的上下文
	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()

	// 创建任务组, 有任务返回错误时通知其余任务退出
	group, workerCtx := errgroup.WithContext(workCtx)

	// 创建独立的消息拉取上下文, 支持单独停止 Poll
	pollCtx, stopPoll := context.WithCancel(workerCtx)
	defer stopPoll()

	// 初始化分区队列并启动各分区的顺序处理任务
	queues := startPartitionWorkers(workerCtx, group, client, c, persist)

	// 统一拉取 Kafka 消息并按分区分发
	group.Go(func() error {
		for pollCtx.Err() == nil {
			// 拉取 Kafka 消息并限制本轮所有分区的消息总数
			fetches := client.PollRecords(pollCtx, conf.MaxPollRecords)

			// Poll 可能阻塞, 返回后需再次检查任务组是否已取消
			if err := workerCtx.Err(); err != nil {
				return err
			}

			// 正常停机时仍需继续分发本轮已返回的消息
			if pollErr := pollCtx.Err(); pollErr != nil && fetches.Empty() {
				errs := fetches.Errors()

				// 仅忽略取消 Poll 直接产生的错误, 避免掩盖其他拉取错误
				if len(errs) == 1 && errs[0].Topic == "" && errs[0].Partition == -1 && errs[0].Err == pollErr {
					break
				}
			}

			// 按分区顺序分发消息并检查暂停水位
			if err := dispatchRecords(fetches, topic, queues, pauseAt); err != nil {
				return err
			}
		}

		// 强制取消时直接返回错误, 仅在正常停机时关闭队列
		if err := workerCtx.Err(); err != nil {
			return err
		}

		// 消息分发结束后由 Poll 任务统一关闭队列, 避免向已关闭的队列发送消息
		for i := range queues {
			close(queues[i].records)
		}

		return nil
	})

	done := make(chan error, 1) // 任务组退出结果

	// 等待全部任务退出并传递首个错误
	go func() {
		done <- group.Wait()
	}()

	// 全部分区暂停时 Poll 可能一直阻塞, 低水位检查独立运行
	ticker := time.NewTicker(resumeCheckInterval) // 低水位检查定时器
	defer ticker.Stop()

	for {
		select {
		case err := <-done:
			return err

		case <-stop:
			// 停止拉取新消息, 等待各分区处理剩余消息
			stopPoll()

			return waitForDrain(done, cancelWork)

		case <-ticker.C:
			// 任务组已取消时停止水位检查, 等待任务退出并返回原始错误
			if workerCtx.Err() != nil {
				return <-done
			}

			// 定期检查各分区队列水位并恢复符合条件的分区拉取
			for i := range queues {
				queues[i].resumeIfReady(resumeAt)
			}
		}
	}
}

// startPartitionWorkers 创建各分区的消息队列并启动顺序处理任务
func startPartitionWorkers(ctx context.Context, group *errgroup.Group, client pollClient, c config.Config, persist persistFunc) []partitionQueue {
	topic := c.KafkaConf.Topic              // 订单事件 Topic
	count := c.KafkaConf.ExpectedPartitions // Topic 预期分区数
	conf := c.ConsumerConf                  // 订单事件消费配置

	dbSlots := make(chan struct{}, conf.MaxConcurrentTransactions) // 所有分区共享的数据库事务并发名额
	queues := make([]partitionQueue, count)                        // 各分区独立的消息队列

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

	return queues
}

// waitForDrain 等待各分区处理剩余消息, 超时后取消全部任务
func waitForDrain(done <-chan error, cancelWork context.CancelFunc) error {
	timer := time.NewTimer(drainTimeout) // 优雅关闭超时定时器
	defer timer.Stop()

	select {
	case err := <-done:
		return err

	case <-timer.C:
		// 取消任务后等待全部任务退出, 避免提前释放数据库和 Kafka 客户端
		cancelWork()
		err := <-done

		return errors.Join(fmt.Errorf("game order consumer drain timeout: %w", context.DeadlineExceeded), err)
	}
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
