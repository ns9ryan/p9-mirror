package kafka

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/event"
)

const (
	initialRetryDelay = time.Second      // 数据库首次重试等待时间
	maxRetryDelay     = 30 * time.Second // 数据库最大重试等待时间
)

// ErrRetryBatch 表示当前批次已确认未提交且允许重试
var ErrRetryBatch = errors.New("game order consumer: retry batch")

// ==================== 分区消费 ====================

// OrderRecord 保存已解码并通过校验的订单事件
type OrderRecord struct {
	Offset int64            // Kafka 消息 Offset
	Event  event.OrderEvent // 订单变更事件
}

// partitionWorker 负责单个分区的顺序消费和批量持久化
type partitionWorker struct {
	// 分区信息
	topic     string // Kafka Topic
	partition int32  // Kafka 分区编号

	// 批量消费配置
	batchSize int           // 每批最大消息数量
	batchWait time.Duration // 每批最大组批等待时间

	// 持久化控制
	dbSlots chan struct{} // 所有分区共享的数据库事务并发名额

	// 业务处理
	persist func(context.Context, int32, []OrderRecord) error // 持久化订单事件及消费进度
	pause   func(*kgo.Record, error)                          // 记录非法事件并暂停当前分区
}

// run 顺序处理当前分区的消息
// 正常关闭时由分发端关闭队列, Context 取消用于终止处理
func (w *partitionWorker) run(ctx context.Context, records <-chan *kgo.Record) error {
	if w.batchSize <= 0 || w.batchWait <= 0 {
		return errors.New("game order consumer: invalid batch config")
	}

	if records == nil || cap(w.dbSlots) == 0 || w.persist == nil || w.pause == nil {
		return errors.New("game order consumer: invalid partition worker")
	}

	// 每个分区独立维护当前批次
	batch := make([]OrderRecord, 0, w.batchSize)

	var deadline time.Time
	var timeout <-chan time.Time

	// 当前批次成功持久化后才能继续处理后续消息
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}

		if err := w.persistBatch(ctx, batch); err != nil {
			return err
		}

		// 释放事件引用并复用切片容量
		clear(batch)
		batch = batch[:0]
		timeout = nil

		return nil
	}

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()

		// 达到最大组批等待时间
		case <-timeout:
			if err := flush(); err != nil {
				return err
			}

		case record, ok := <-records:
			// 分发端停止发送消息后提交剩余批次
			if !ok {
				return flush()
			}

			// 防止消息被错误分发到其他分区
			if record == nil || record.Topic != w.topic || record.Partition != w.partition {
				return fmt.Errorf(
					"game order consumer: unexpected record for topic %q partition %d",
					w.topic,
					w.partition,
				)
			}

			// 队列持续有消息时也必须遵守组批截止时间
			if len(batch) > 0 && !time.Now().Before(deadline) {
				if err := flush(); err != nil {
					return err
				}
			}

			// 解码并校验事件内容及 Kafka 消息 Key
			orderEvent, err := event.DecodeRecord(record.Key, record.Value)
			if err != nil {
				// 暂停当前分区, 仅提交非法事件之前的正常消息
				w.pause(record, err)

				return flush()
			}

			// 首条消息进入批次时开始计时
			if len(batch) == 0 {
				deadline = time.Now().Add(w.batchWait)
				timeout = time.After(time.Until(deadline))
			}

			batch = append(batch, OrderRecord{
				Offset: record.Offset, // 当前消息 Offset
				Event:  orderEvent,    // 已校验的订单事件
			})

			// 达到批量数量上限
			if len(batch) == w.batchSize {
				if err := flush(); err != nil {
					return err
				}
			}
		}
	}
}

// ==================== 批量持久化 ====================

// persistBatch 持久化当前批次并对明确允许重试的错误执行指数退避
func (w *partitionWorker) persistBatch(ctx context.Context, batch []OrderRecord) error {
	delay := initialRetryDelay

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		err := w.persistOnce(ctx, batch)
		if err == nil {
			return nil
		}

		// 仅允许重试已经确认未提交的事务
		if !errors.Is(err, ErrRetryBatch) {
			return fmt.Errorf(
				"persist game order batch: topic=%s partition=%d first_offset=%d last_offset=%d: %w",
				w.topic,
				w.partition,
				batch[0].Offset,
				batch[len(batch)-1].Offset,
				err,
			)
		}

		// 首次失败立即告警, 持续故障时限制重复日志
		if delay == initialRetryDelay || delay == maxRetryDelay {
			logx.Errorf(
				"retry game order batch: topic=%s partition=%d first_offset=%d last_offset=%d delay=%s err=%v",
				w.topic,
				w.partition,
				batch[0].Offset,
				batch[len(batch)-1].Offset,
				delay,
				err,
			)
		}

		// 退避等待期间不占用数据库事务并发名额
		select {
		case <-ctx.Done():
			return ctx.Err()

		case <-time.After(delay):
			delay = min(delay*2, maxRetryDelay)
		}
	}
}

// persistOnce 申请共享数据库事务名额并执行一次批量持久化
func (w *partitionWorker) persistOnce(ctx context.Context, batch []OrderRecord) error {
	select {
	case <-ctx.Done():
		return ctx.Err()

	case w.dbSlots <- struct{}{}:
	}

	defer func() {
		<-w.dbSlots
	}()

	if err := ctx.Err(); err != nil {
		return err
	}

	// 持久化函数必须同步完成, 不得保留当前批次的切片引用
	return w.persist(ctx, w.partition, batch)
}
