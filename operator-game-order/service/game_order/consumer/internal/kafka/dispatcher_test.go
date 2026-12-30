package kafka

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/service/game_order/consumer/internal/config"
)

const dispatcherTestTopic = "p9-game-order-events" // 调度测试使用的订单事件 Topic

// ==================== 分区调度与背压测试 ====================

// TestDispatcherBackpressure 验证慢分区隔离及全部分区暂停后的独立恢复
func TestDispatcherBackpressure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, client := newTestDispatcher()

		// 每个信号允许对应分区提交一批, 初始只放行分区 1 的第一批
		allowPersist := [2]chan struct{}{
			make(chan struct{}, 1), // 分区 0 的持久化信号
			make(chan struct{}, 1), // 分区 1 的持久化信号
		}
		allowPersist[1] <- struct{}{}

		var savedOffsets [2][]int64 // 各分区模拟持久化的消息 Offset

		// 模拟各分区的批量持久化
		persist := func(ctx context.Context, partition int32, batch []OrderRecord) error {
			select {
			case <-ctx.Done():
				return ctx.Err()

			case <-allowPersist[partition]:
				for _, record := range batch {
					savedOffsets[partition] = append(savedOffsets[partition], record.Offset)
				}

				return nil
			}
		}

		// 启动分区调度器
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		done := make(chan error, 1) // 调度器退出结果

		go func() {
			done <- runDispatcher(ctx, nil, client, c, persist)
		}()

		// 模拟一轮 Poll, 等待分发和处理任务再次阻塞
		send := func(partition int32, offsets ...int64) {
			t.Helper()

			fetch := newTestFetch(t, partition, offsets...)

			select {
			case client.fetches <- kgo.Fetches{fetch}:
				synctest.Wait()

			case err := <-done:
				t.Fatalf("dispatcher stopped: %v", err)

			case <-time.After(time.Second):
				t.Fatalf("poll blocked for partition %d", partition)
			}
		}

		// 等待队列变化后推进一个低水位检查周期
		advanceCheck := func() {
			synctest.Wait()
			time.Sleep(resumeCheckInterval)
			synctest.Wait()
		}

		// 分区 0 的 100 等待提交, 仅 101 排队时不应暂停
		send(0, 100)
		send(0, 101)

		client.checkCalls(t, [2]int{}, [2]int{})

		// 102 触发高水位暂停后仍需接收本轮的 103
		send(0, 102, 103)

		client.checkCalls(t, [2]int{1, 0}, [2]int{})

		// 分区 0 暂停期间分区 1 仍可正常提交
		send(1, 200)

		if !slices.Equal(savedOffsets[1], []int64{200}) {
			t.Fatalf("unexpected partition 1 offsets: %v", savedOffsets[1])
		}

		// 两个分区均暂停, 后续不再向 Poll 提供消息
		send(1, 201)
		send(1, 202, 203)

		client.checkCalls(t, [2]int{1, 1}, [2]int{})

		// 分区 0 仍有 2 条消息排队, 尚未降至低水位
		allowPersist[0] <- struct{}{}
		advanceCheck()

		client.checkCalls(t, [2]int{1, 1}, [2]int{})

		// 分区 0 恰好剩余 1 条消息排队, 仅恢复当前分区
		allowPersist[0] <- struct{}{}
		advanceCheck()

		client.checkCalls(t, [2]int{1, 1}, [2]int{1, 0})

		// 放行全部剩余批次, 确认两个分区各恢复一次
		close(allowPersist[0])
		close(allowPersist[1])
		advanceCheck()

		client.checkCalls(t, [2]int{1, 1}, [2]int{1, 1})

		// 核对各分区消息的完整性及处理顺序
		if !slices.Equal(savedOffsets[0], []int64{100, 101, 102, 103}) ||
			!slices.Equal(savedOffsets[1], []int64{200, 201, 202, 203}) {
			t.Fatalf("unexpected saved offsets: %v", savedOffsets)
		}

		// 强制取消阻塞中的 Poll 并等待调度器退出
		cancel()

		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected dispatcher error: %v", err)
		}
	})
}

// ==================== 调度器关闭测试 ====================

// TestDispatcherShutdown 验证停机时继续分发本轮消息并提交未满批次
func TestDispatcherShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, client := newTestDispatcher()
		c.ConsumerConf.BatchSize = 3         // 满 3 条时提交
		c.ConsumerConf.BatchWait = time.Hour // 排除组批超时的影响

		// 模拟取消 Poll 时仍返回本轮已拉取的消息
		client.onCancel = kgo.Fetches{newTestFetch(t, 0, 102, 103)}

		var batches [][]int64 // 各批次提交的消息 Offset

		// 模拟批量持久化并记录各批次的消息
		persist := func(ctx context.Context, _ int32, batch []OrderRecord) error {
			if err := ctx.Err(); err != nil {
				return err
			}

			// 处理器提交后会复用批次切片, 只保留 Offset
			offsets := make([]int64, len(batch))

			for i, record := range batch {
				offsets[i] = record.Offset
			}

			batches = append(batches, offsets)

			return nil
		}

		stop := make(chan struct{}) // 正常关闭信号
		done := make(chan error, 1) // 调度器退出结果

		// 启动分区调度器
		go func() {
			done <- runDispatcher(t.Context(), stop, client, c, persist)
		}()

		// 首轮只有两条消息, 等待处理器组批及下一轮 Poll 阻塞
		client.fetches <- kgo.Fetches{newTestFetch(t, 0, 100, 101)}
		synctest.Wait()

		// 发出正常关闭信号
		close(stop)

		if err := <-done; err != nil {
			t.Fatal(err)
		}

		// 102 补满首批, 103 在队列关闭后单独提交
		if len(batches) != 2 || !slices.Equal(batches[0], []int64{100, 101, 102}) ||
			!slices.Equal(batches[1], []int64{103}) {
			t.Fatalf("unexpected batches: %v", batches)
		}
	})
}

// TestDispatcherDrainTimeout 验证正常关闭超时后取消在途持久化
func TestDispatcherDrainTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, client := newTestDispatcher()

		stop := make(chan struct{}) // 正常关闭信号
		done := make(chan error, 1) // 调度器退出结果

		// 模拟数据库操作阻塞, 直到收到强制取消信号
		started := make(chan struct{}) // 持久化开始信号

		persist := func(ctx context.Context, _ int32, _ []OrderRecord) error {
			close(started)

			<-ctx.Done()

			return ctx.Err()
		}

		// 启动分区调度器
		go func() {
			done <- runDispatcher(t.Context(), stop, client, c, persist)
		}()

		// 发送消息并等待持久化开始
		client.fetches <- kgo.Fetches{newTestFetch(t, 0, 100)}
		<-started

		// 从正常关闭开始计时, 到达关闭时限后才允许取消持久化
		start := time.Now()
		close(stop)

		if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("unexpected drain error: %v", err)
		}

		// 核对实际等待时间
		if elapsed := time.Since(start); elapsed != drainTimeout {
			t.Fatalf("unexpected drain time: %s", elapsed)
		}
	})
}

// ==================== 故障暂停测试 ====================

// TestDispatcherFault 验证提交前序合法消息时故障分区已停止接收新消息
func TestDispatcherFault(t *testing.T) {
	tests := []struct {
		name    string // 测试场景
		pauseAt int    // 暂停拉取的队列水位
	}{
		{"without backpressure", 3},
		{"with backpressure", 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 创建单分区消息处理器
			worker := newTestPartitionWorker(t)
			worker.batchWait = time.Hour // 避免组批超时提前提交

			// 创建模拟 Kafka 客户端及分区队列
			client := &testPollClient{topic: worker.topic}

			queue := partitionQueue{
				client:  client,                                               // 模拟 Kafka 客户端
				target:  map[string][]int32{worker.topic: {worker.partition}}, // 当前 Topic 和分区
				records: make(chan *kgo.Record, 4),                            // 当前分区的有界队列
			}

			// 构造一条合法消息和一条非法消息
			valid := newTestOrderRecord(t, 101)
			invalid := newTestOrderRecord(t, 102)
			invalid.Key = nil // 模拟消息 Key 缺失

			// 先将两条消息入队, 高水位为 2 时会提前触发背压
			for _, record := range []*kgo.Record{valid, invalid} {
				if err := queue.enqueue(record, tt.pauseAt); err != nil {
					t.Fatal(err)
				}
			}

			next := newTestOrderRecord(t, 103) // 故障暂停后到达的消息
			var savedOffsets []int64           // 已持久化的消息 Offset

			// 接入实际的故障暂停逻辑并模拟持久化
			worker.pause = queue.pauseInvalid
			worker.persist = func(_ context.Context, _ int32, batch []OrderRecord) error {
				// 此时 run 尚未返回, 即使队列已空也不能恢复拉取
				queue.resumeIfReady(0)

				client.checkCalls(t, [2]int{1, 0}, [2]int{})

				// 模拟提交前序消息期间继续收到当前分区的消息
				if err := queue.enqueue(next, tt.pauseAt); err != nil {
					return err
				}

				// 记录本次持久化的消息 Offset
				for _, record := range batch {
					savedOffsets = append(savedOffsets, record.Offset)
				}

				return nil
			}

			// 限制等待时间, 避免非法事件未触发暂停时测试一直阻塞
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()

			// 执行单分区消息处理
			if err := worker.run(ctx, queue.records); err != nil {
				t.Fatal(err)
			}

			// 仅允许提交 101, 故障后的 103 不得入队
			if !slices.Equal(savedOffsets, []int64{101}) || len(queue.records) != 0 {
				t.Fatalf("unexpected saved offsets: %v, queued: %d", savedOffsets, len(queue.records))
			}
		})
	}
}

// TestDispatcherFetchError 验证本轮拉取存在错误时停止分发并保留错误原因
func TestDispatcherFetchError(t *testing.T) {
	// 同一轮 Poll 同时包含正常消息和拉取错误
	fetch := newTestFetch(t, 0, 100)
	fetches := append(kgo.Fetches{fetch}, kgo.NewErrFetch(kgo.ErrClientClosed)...)

	// 初始化分区队列
	queues := make([]partitionQueue, 1)
	queues[0].records = make(chan *kgo.Record, 4)

	// 验证拉取错误能够正确返回
	err := dispatchRecords(fetches, dispatcherTestTopic, queues, 2)
	if !errors.Is(err, kgo.ErrClientClosed) {
		t.Fatalf("unexpected poll error: %v", err)
	}

	// 本轮存在拉取错误时禁止提前分发消息
	if len(queues[0].records) != 0 {
		t.Fatal("unexpected dispatch after poll error")
	}
}

// ==================== 模拟 Kafka 客户端 ====================

// testPollClient 模拟两个固定分区的消息拉取及暂停恢复操作
type testPollClient struct {
	// 消息拉取
	topic          string           // 订单事件 Topic
	maxPollRecords int              // 单次 Poll 预期消息上限
	fetches        chan kgo.Fetches // 模拟 Poll 返回结果
	onCancel       kgo.Fetches      // 取消 Poll 时额外模拟的返回结果

	// 分区控制
	mu          sync.Mutex // 保护暂停和恢复次数
	pauseCalls  [2]int     // 各分区暂停拉取次数
	resumeCalls [2]int     // 各分区恢复拉取次数
}

// PollRecords 校验单次拉取上限并等待模拟消息
func (c *testPollClient) PollRecords(ctx context.Context, limit int) kgo.Fetches {
	// 校验调度器传入的单次拉取上限
	if limit != c.maxPollRecords {
		return kgo.NewErrFetch(fmt.Errorf("unexpected poll limit: expected %d, got %d", c.maxPollRecords, limit))
	}

	// 等待模拟消息或上下文取消
	select {
	case <-ctx.Done():
		// 模拟取消 Poll 时仍有消息返回
		if c.onCancel != nil {
			return c.onCancel
		}

		return kgo.NewErrFetch(ctx.Err())

	case fetches := <-c.fetches:
		return fetches
	}
}

// PauseFetchPartitions 记录指定分区的暂停拉取次数
func (c *testPollClient) PauseFetchPartitions(target map[string][]int32) map[string][]int32 {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, partition := range target[c.topic] {
		c.pauseCalls[partition]++
	}

	return nil
}

// ResumeFetchPartitions 记录指定分区的恢复拉取次数
func (c *testPollClient) ResumeFetchPartitions(target map[string][]int32) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, partition := range target[c.topic] {
		c.resumeCalls[partition]++
	}
}

// checkCalls 按分区编号核对暂停和恢复拉取次数
func (c *testPollClient) checkCalls(t *testing.T, wantPauses, wantResumes [2]int) {
	t.Helper()

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.pauseCalls != wantPauses || c.resumeCalls != wantResumes {
		t.Fatalf("pauses=%v resumes=%v, want %v and %v", c.pauseCalls, c.resumeCalls, wantPauses, wantResumes)
	}
}

// ==================== 测试辅助函数 ====================

// newTestDispatcher 创建两个固定分区的测试配置和模拟客户端
func newTestDispatcher() (config.Config, *testPollClient) {
	// 使用小容量队列验证高低水位边界
	var c config.Config
	c.KafkaConf.Topic = dispatcherTestTopic // 订单事件 Topic
	c.KafkaConf.ExpectedPartitions = 2      // Topic 预期分区数
	c.ConsumerConf = config.ConsumerConf{
		// 消息拉取与分区队列
		MaxPollRecords: 2,  // 单次 Poll 最多拉取 2 条消息
		QueueCapacity:  4,  // 每个分区的队列容量
		PausePercent:   50, // 队列达到 2 条时暂停拉取
		ResumePercent:  25, // 队列降至 1 条时恢复拉取

		// 批量持久化
		BatchSize:                 1,           // 每批只处理 1 条消息
		BatchWait:                 time.Second, // 最大组批等待时间
		MaxConcurrentTransactions: 2,           // 允许两个分区并行持久化
	}

	// 创建模拟 Kafka 客户端
	client := &testPollClient{
		topic:          c.KafkaConf.Topic,             // 订单事件 Topic
		maxPollRecords: c.ConsumerConf.MaxPollRecords, // 单次 Poll 预期消息上限
		fetches:        make(chan kgo.Fetches),        // 模拟 Poll 返回结果
	}

	return c, client
}

// newTestFetch 按指定的分区和 Offset 顺序构造 Kafka 拉取结果
func newTestFetch(t *testing.T, partition int32, offsets ...int64) kgo.Fetch {
	t.Helper()

	// 构造当前分区的消息列表
	part := kgo.FetchPartition{Partition: partition}

	for _, offset := range offsets {
		record := newTestOrderRecord(t, offset)
		record.Partition = partition
		part.Records = append(part.Records, record)
	}

	// 构造订单事件 Topic 的拉取结果
	topic := kgo.FetchTopic{
		Topic:      dispatcherTestTopic,        // 订单事件 Topic
		Partitions: []kgo.FetchPartition{part}, // 当前分区的消息
	}

	return kgo.Fetch{Topics: []kgo.FetchTopic{topic}}
}
