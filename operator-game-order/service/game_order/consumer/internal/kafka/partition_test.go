package kafka

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/event"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/operationpb"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc/orderpb"
)

// ==================== 分区组批测试 ====================

// TestPartitionBatchSize 验证达到批量上限后立即提交并在关闭时提交剩余消息
func TestPartitionBatchSize(t *testing.T) {
	w := newTestPartitionWorker(t)
	w.batchSize = 3
	w.batchWait = time.Hour

	records := make(chan *kgo.Record, 5)

	for offset := int64(100); offset < 105; offset++ {
		records <- newTestOrderRecord(t, offset)
	}

	close(records)

	var batches [][]int64

	w.persist = func(_ context.Context, partition int32, batch []OrderRecord) error {
		if partition != w.partition {
			t.Errorf("unexpected partition: %d", partition)
		}

		offsets := make([]int64, len(batch))
		for i, record := range batch {
			offsets[i] = record.Offset
		}

		batches = append(batches, offsets)

		return nil
	}

	if err := w.run(t.Context(), records); err != nil {
		t.Fatal(err)
	}

	if len(batches) != 2 {
		t.Fatalf("unexpected batch count: %d", len(batches))
	}

	// 第一批达到数量上限
	if len(batches[0]) != 3 ||
		batches[0][0] != 100 ||
		batches[0][1] != 101 ||
		batches[0][2] != 102 {
		t.Fatalf("unexpected first batch: %v", batches[0])
	}

	// 第二批在队列关闭后提交
	if len(batches[1]) != 2 ||
		batches[1][0] != 103 ||
		batches[1][1] != 104 {
		t.Fatalf("unexpected second batch: %v", batches[1])
	}
}

// TestPartitionBatchTimeout 验证等待时间从首条消息开始计算
func TestPartitionBatchTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newTestPartitionWorker(t)

		records := make(chan *kgo.Record, 2)

		first := newTestOrderRecord(t, 100)
		second := newTestOrderRecord(t, 101)

		start := time.Now()
		calls := 0

		w.persist = func(_ context.Context, _ int32, batch []OrderRecord) error {
			calls++

			if len(batch) != 2 {
				t.Errorf("unexpected batch size: %d", len(batch))
			}

			if elapsed := time.Since(start); elapsed != 50*time.Millisecond {
				t.Errorf("unexpected batch wait: %s", elapsed)
			}

			return nil
		}

		records <- first

		go func() {
			// 第二条消息到达时不能重新开始计时
			time.Sleep(30 * time.Millisecond)
			records <- second

			time.Sleep(40 * time.Millisecond)
			close(records)
		}()

		if err := w.run(t.Context(), records); err != nil {
			t.Fatal(err)
		}

		if calls != 1 {
			t.Fatalf("unexpected persistence calls: %d", calls)
		}
	})
}

// TestPartitionEmptyQueue 验证空队列关闭时不提交空批次
func TestPartitionEmptyQueue(t *testing.T) {
	w := newTestPartitionWorker(t)

	records := make(chan *kgo.Record)
	close(records)

	w.persist = func(context.Context, int32, []OrderRecord) error {
		t.Error("unexpected empty batch persistence")
		return nil
	}

	if err := w.run(t.Context(), records); err != nil {
		t.Fatal(err)
	}
}

// ==================== 非法事件隔离测试 ====================

// TestPartitionInvalidEvent 验证非法事件之前的正常消息可以独立提交
func TestPartitionInvalidEvent(t *testing.T) {
	tests := []struct {
		name          string // 测试场景
		invalidOffset int64  // 非法事件 Offset
		wantCount     int    // 预期持久化数量
		wantNext      int64  // 预期下一次消费位置
	}{
		{
			name:          "invalid first event",
			invalidOffset: 100,
			wantCount:     0,
			wantNext:      100,
		},
		{
			name:          "invalid middle event",
			invalidOffset: 102,
			wantCount:     2,
			wantNext:      102,
		},
		{
			name:          "invalid last event",
			invalidOffset: 104,
			wantCount:     4,
			wantNext:      104,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newTestPartitionWorker(t)
			w.batchWait = time.Hour

			records := make(chan *kgo.Record, 5)

			for offset := int64(100); offset < 105; offset++ {
				record := newTestOrderRecord(t, offset)

				if offset == tt.invalidOffset {
					record.Value = []byte("{")
				}

				records <- record
			}

			close(records)

			paused := false
			persisted := 0
			nextOffset := int64(100)

			w.pause = func(record *kgo.Record, err error) {
				paused = true

				if record.Offset != tt.invalidOffset {
					t.Errorf("unexpected invalid offset: %d", record.Offset)
				}

				if err == nil {
					t.Error("expected decode error")
				}
			}

			w.persist = func(_ context.Context, _ int32, batch []OrderRecord) error {
				if !paused {
					t.Error("partition should be paused before persistence")
				}

				for _, record := range batch {
					if record.Offset >= tt.invalidOffset {
						t.Errorf("unexpected persisted offset: %d", record.Offset)
					}

					persisted++
					nextOffset = record.Offset + 1
				}

				return nil
			}

			if err := w.run(t.Context(), records); err != nil {
				t.Fatal(err)
			}

			if !paused {
				t.Fatal("partition was not paused")
			}

			if persisted != tt.wantCount {
				t.Fatalf("unexpected persisted count: %d", persisted)
			}

			if nextOffset != tt.wantNext {
				t.Fatalf("unexpected next offset: %d", nextOffset)
			}

			// 非法事件之后的消息不能继续处理
			if remaining := len(records); remaining != int(104-tt.invalidOffset) {
				t.Fatalf("unexpected remaining records: %d", remaining)
			}
		})
	}
}

// TestPartitionInvalidEventPersistenceFailed 验证非法事件之前的正常批次提交失败时保留错误
func TestPartitionInvalidEventPersistenceFailed(t *testing.T) {
	w := newTestPartitionWorker(t)
	w.batchWait = time.Hour

	records := make(chan *kgo.Record, 3)

	records <- newTestOrderRecord(t, 100)

	invalid := newTestOrderRecord(t, 101)
	invalid.Key = nil

	records <- invalid
	records <- newTestOrderRecord(t, 102)

	close(records)

	persistErr := errors.New("persist failed")
	paused := false

	w.pause = func(record *kgo.Record, err error) {
		paused = true
	}

	w.persist = func(_ context.Context, _ int32, batch []OrderRecord) error {
		if len(batch) != 1 || batch[0].Offset != 100 {
			t.Error("unexpected batch before invalid event")
		}

		return persistErr
	}

	err := w.run(t.Context(), records)

	if !errors.Is(err, persistErr) {
		t.Fatalf("unexpected error: %v", err)
	}

	if !paused {
		t.Fatal("partition was not paused")
	}

	if len(records) != 1 {
		t.Fatal("unexpected consumption after invalid event")
	}
}

// ==================== 持久化重试测试 ====================

// TestPartitionRetry 验证指数退避及最大重试等待时间
func TestPartitionRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newTestPartitionWorker(t)

		records := make(chan *kgo.Record, 1)
		records <- newTestOrderRecord(t, 100)
		close(records)

		delays := []time.Duration{
			time.Second,
			2 * time.Second,
			4 * time.Second,
			8 * time.Second,
			16 * time.Second,
			30 * time.Second,
			30 * time.Second,
		}

		var lastAttempt time.Time
		calls := 0

		w.persist = func(_ context.Context, _ int32, batch []OrderRecord) error {
			if len(batch) != 1 || batch[0].Offset != 100 {
				t.Error("retry batch changed")
			}

			if calls > 0 {
				elapsed := time.Since(lastAttempt)

				if elapsed != delays[calls-1] {
					t.Errorf("unexpected retry delay: expected %s, got %s", delays[calls-1], elapsed)
				}
			}

			lastAttempt = time.Now()
			calls++

			if calls <= len(delays) {
				return ErrRetryBatch
			}

			return nil
		}

		if err := w.run(t.Context(), records); err != nil {
			t.Fatal(err)
		}

		if calls != len(delays)+1 {
			t.Fatalf("unexpected persistence calls: %d", calls)
		}

		if len(w.dbSlots) != 0 {
			t.Fatal("database slot was not released")
		}
	})
}

// TestPartitionRetryCanceled 验证重试等待期间释放事务名额并响应取消
func TestPartitionRetryCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newTestPartitionWorker(t)

		records := make(chan *kgo.Record, 1)
		records <- newTestOrderRecord(t, 100)
		close(records)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		calls := 0

		w.persist = func(context.Context, int32, []OrderRecord) error {
			calls++
			return ErrRetryBatch
		}

		done := make(chan error, 1)

		go func() {
			done <- w.run(ctx, records)
		}()

		// 等待首次持久化失败并进入退避等待
		synctest.Wait()

		if calls != 1 {
			t.Fatalf("unexpected persistence calls: %d", calls)
		}

		if len(w.dbSlots) != 0 {
			t.Fatal("database slot occupied during retry delay")
		}

		cancel()

		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

// TestPartitionPersistenceFailed 验证不可重试错误立即返回
func TestPartitionPersistenceFailed(t *testing.T) {
	w := newTestPartitionWorker(t)
	w.batchSize = 1

	records := make(chan *kgo.Record, 2)
	records <- newTestOrderRecord(t, 100)
	records <- newTestOrderRecord(t, 101)
	close(records)

	persistErr := errors.New("non-retryable persistence error")
	calls := 0

	w.persist = func(context.Context, int32, []OrderRecord) error {
		calls++
		return persistErr
	}

	err := w.run(t.Context(), records)

	if !errors.Is(err, persistErr) {
		t.Fatalf("unexpected error: %v", err)
	}

	if calls != 1 {
		t.Fatalf("unexpected persistence calls: %d", calls)
	}

	if len(records) != 1 {
		t.Fatal("unexpected consumption after persistence failure")
	}

	if len(w.dbSlots) != 0 {
		t.Fatal("database slot was not released")
	}
}

// ==================== 测试辅助函数 ====================

// newTestPartitionWorker 创建单分区测试处理器
func newTestPartitionWorker(t *testing.T) *partitionWorker {
	t.Helper()

	return &partitionWorker{
		topic:     "p9-game-order-events", // Kafka Topic
		partition: 0,                      // Kafka 分区编号
		batchSize: 500,                    // 每批最大消息数量
		batchWait: 50 * time.Millisecond,  // 最大组批等待时间
		dbSlots:   make(chan struct{}, 1), // 数据库事务并发名额

		pause: func(record *kgo.Record, err error) {
			t.Errorf("unexpected partition pause: offset=%d err=%v", record.Offset, err)
		},
	}
}

// newTestOrderRecord 创建合法的订单取消事件
func newTestOrderRecord(t *testing.T, offset int64) *kgo.Record {
	t.Helper()

	e := event.OrderEvent{
		SchemaVersion: event.CurrentSchemaVersion, // 事件协议版本
		OperatorCode:  "OP_TEST",                  // 所属厅业务编码
		OrderNo:       "ORDER-001",                // P9 内部订单号
		OccurredAt:    1700000000000,              // 事件产生时间
		RequestID:     uuid.New(),                 // 请求 ID
		OperationType: operationpb.OrderOperationType_ORDER_OPERATION_TYPE_CANCEL_BET,

		Change: &event.OrderChange{
			Version: 2, // 订单状态版本号
			Status:  orderpb.OrderStatus_ORDER_STATUS_CANCELED,
		},
	}

	key, value, err := event.EncodeRecord(e)
	if err != nil {
		t.Fatal(err)
	}

	return &kgo.Record{
		Topic:     "p9-game-order-events", // Kafka Topic
		Partition: 0,                      // Kafka 分区编号
		Offset:    offset,                 // Kafka 消息 Offset
		Key:       key,                    // 订单事件 Key
		Value:     value,                  // 订单事件内容
	}
}
