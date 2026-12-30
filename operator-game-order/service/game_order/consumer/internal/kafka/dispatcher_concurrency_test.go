package kafka

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// ==================== 跨分区并发测试 ====================

// TestDispatcherTransactionLimit 验证各分区共享事务名额及停机时的处理行为
func TestDispatcherTransactionLimit(t *testing.T) {
	tests := []struct {
		name        string // 测试场景
		limit       int    // 共享数据库事务并发上限
		forceCancel bool   // 是否强制取消
	}{
		{"one slot", 1, false},
		{"two slots", 2, false},
		{"cancel while waiting", 1, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, client := newTestDispatcher()
				c.ConsumerConf.MaxConcurrentTransactions = tt.limit // 共享数据库事务并发上限

				var calls [2]int               // 各分区进入持久化的次数
				release := make(chan struct{}) // 模拟数据库允许提交

				// 持续占用事务名额, 直到允许提交或收到强制取消信号
				persist := func(ctx context.Context, partition int32, _ []OrderRecord) error {
					calls[partition]++

					select {
					case <-ctx.Done():
						return ctx.Err()

					case <-release:
						return nil
					}
				}

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				stop := make(chan struct{}) // 正常关闭信号
				done := make(chan error, 1) // 调度器退出结果

				// 启动分区调度器
				go func() {
					done <- runDispatcher(ctx, stop, client, c, persist)
				}()

				// 同一轮 Poll 向两个分区各分发一条消息
				client.fetches <- kgo.Fetches{newTestFetch(t, 0, 100), newTestFetch(t, 1, 200)}
				synctest.Wait()

				// 首批事务尚未结束, 此时的调用次数就是实际并发数
				if got := calls[0] + calls[1]; got != tt.limit {
					t.Fatalf("unexpected concurrent transactions: got %d, want %d", got, tt.limit)
				}

				// 强制取消时等待名额的分区不得再执行持久化
				if tt.forceCancel {
					cancel()

					if err := <-done; !errors.Is(err, context.Canceled) {
						t.Fatalf("unexpected dispatcher error: %v", err)
					}

					if calls[0]+calls[1] != tt.limit {
						t.Fatalf("unexpected persistence after cancellation: %v", calls)
					}

					return
				}

				// 正常关闭时仍需处理等待事务名额的消息
				close(stop)
				synctest.Wait()
				close(release)

				if err := <-done; err != nil {
					t.Fatal(err)
				}

				// 两个分区的消息均应完成持久化
				if calls != [2]int{1, 1} {
					t.Fatalf("unexpected persistence calls: %v", calls)
				}
			})
		})
	}
}

// TestDispatcherRetryIsolation 验证退避期间释放共享事务名额并保持分区内顺序
func TestDispatcherRetryIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, client := newTestDispatcher()
		c.ConsumerConf.MaxConcurrentTransactions = 1 // 两个分区共享一个事务名额

		var attempts [2][]int64 // 各分区每次尝试持久化的消息 Offset
		var delay time.Duration // 从首轮 Poll 到分区 1 提交的耗时
		start := time.Now()     // 测试开始时的虚拟时间

		// 模拟分区 0 首次持久化失败且允许重试
		persist := func(_ context.Context, partition int32, batch []OrderRecord) error {
			if len(batch) != 1 {
				return errors.New("expected one record per batch")
			}

			// 记录当前分区尝试持久化的消息 Offset
			attempts[partition] = append(attempts[partition], batch[0].Offset)

			if partition == 0 && len(attempts[0]) == 1 {
				return ErrRetryBatch
			}

			// 记录分区 1 首次提交的耗时
			if partition == 1 {
				delay = time.Since(start)
			}

			return nil
		}

		stop := make(chan struct{}) // 正常关闭信号
		done := make(chan error, 1) // 调度器退出结果

		// 启动分区调度器
		go func() {
			done <- runDispatcher(t.Context(), stop, client, c, persist)
		}()

		// 等待分区 0 的首条消息进入退避
		client.fetches <- kgo.Fetches{newTestFetch(t, 0, 100)}
		synctest.Wait()

		// 退避期间分区 1 可以提交, 分区 0 的 101 必须等待 100 成功
		client.fetches <- kgo.Fetches{newTestFetch(t, 0, 101), newTestFetch(t, 1, 200)}
		synctest.Wait()

		// 正常关闭时允许在时限内重试并处理剩余消息
		close(stop)

		if err := <-done; err != nil {
			t.Fatal(err)
		}

		// 分区 1 必须在分区 0 首次重试前完成提交
		if delay >= initialRetryDelay {
			t.Fatalf("partition 1 waited for retry: %s", delay)
		}

		// 分区 0 先重试 100, 成功后再处理 101
		if !slices.Equal(attempts[0], []int64{100, 100, 101}) || !slices.Equal(attempts[1], []int64{200}) {
			t.Fatalf("unexpected persistence attempts: %v", attempts)
		}
	})
}

// TestDispatcherFaultIsolation 验证故障分区暂停后其他分区仍能正常提交
func TestDispatcherFaultIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, client := newTestDispatcher()
		c.ConsumerConf.BatchSize = 2         // 满 2 条时提交
		c.ConsumerConf.BatchWait = time.Hour // 排除组批超时的影响

		var savedOffsets [2][]int64 // 各分区已提交的消息 Offset

		// 模拟各分区的批量持久化
		persist := func(_ context.Context, partition int32, batch []OrderRecord) error {
			for _, record := range batch {
				savedOffsets[partition] = append(savedOffsets[partition], record.Offset)
			}

			return nil
		}

		stop := make(chan struct{}) // 正常关闭信号
		done := make(chan error, 1) // 调度器退出结果

		// 启动分区调度器
		go func() {
			done <- runDispatcher(t.Context(), stop, client, c, persist)
		}()

		// 两个分区各收到一条合法消息, 均未满批
		client.fetches <- kgo.Fetches{newTestFetch(t, 0, 100), newTestFetch(t, 1, 200)}
		synctest.Wait()

		// 分区 0 的 101 缺少 Key, 同一轮返回的 102 不得提交
		fetch := newTestFetch(t, 0, 101, 102)
		fetch.Topics[0].Partitions[0].Records[0].Key = nil

		client.fetches <- kgo.Fetches{fetch}
		synctest.Wait()

		// 经过低水位检查后故障分区仍应保持暂停
		time.Sleep(resumeCheckInterval)
		synctest.Wait()

		client.checkCalls(t, [2]int{1, 0}, [2]int{})

		// 分区 1 继续接收消息并正常满批提交
		client.fetches <- kgo.Fetches{newTestFetch(t, 1, 201)}
		synctest.Wait()

		// 分区 0 仅提交非法事件之前的消息, 分区 1 正常提交全部消息
		if !slices.Equal(savedOffsets[0], []int64{100}) || !slices.Equal(savedOffsets[1], []int64{200, 201}) {
			t.Fatalf("unexpected saved offsets: %v", savedOffsets)
		}

		// 正常关闭分区调度器
		close(stop)

		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}
