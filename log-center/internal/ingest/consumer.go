// 本文件负责事件批次的摄取、持久化与 Kafka 确认。
package ingest

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/segmentio/kafka-go"
	"oa.98ent.com/p9/log-center/internal/catalog"
)

type Reader interface {
	FetchMessage(context.Context) (kafka.Message, error)
	CommitMessages(context.Context, ...kafka.Message) error
}

type eventJournal interface {
	existing(context.Context, []int64) (map[int64]bool, error)
	stage(context.Context, []delivery, bool) error
}

// Consumer 按批摄取事件，在首写存储确认后提交 Kafka offset。
type Consumer struct {
	reader      Reader
	kafkaMode   bool
	journal     eventJournal
	directory   catalog.Loader
	settings    Settings
	retryPolicy retryPolicy
}

// NewConsumer 组装事件读取、目录解析、首写和确认依赖。
func NewConsumer(reader Reader, kafkaMode bool, journal *MongoEventStore, directory catalog.Loader, settings Settings, maxRetryDelay time.Duration) *Consumer {
	return &Consumer{reader: reader, kafkaMode: kafkaMode, journal: journal, directory: directory,
		settings: settings, retryPolicy: newRetryPolicy(settings, maxRetryDelay)}
}

// Run 停止拉取后仍使用 workCtx 处理已经接管的批次。
func (c *Consumer) Run(fetchCtx, workCtx context.Context) {
	for workCtx.Err() == nil && fetchCtx.Err() == nil {
		first, err := c.reader.FetchMessage(fetchCtx)
		if err != nil {
			if err == io.EOF || fetchCtx.Err() != nil {
				return
			}
			wait(fetchCtx, c.settings.RetryDelay)
			continue
		}
		batch, eof := c.collect(fetchCtx, first)
		if !c.process(workCtx, batch) {
			return
		}
		if eof {
			return
		}
	}
}

// collect 从第一条消息开始凑批，达到批量上限或等待时限后交给后续处理。
func (c *Consumer) collect(ctx context.Context, first kafka.Message) ([]kafka.Message, bool) {
	batch := make([]kafka.Message, 1, c.settings.BatchSize)
	batch[0] = first
	ctx, cancel := context.WithTimeout(ctx, c.settings.BatchWait)
	defer cancel()
	for len(batch) < c.settings.BatchSize {
		message, err := c.reader.FetchMessage(ctx)
		if err != nil {
			return batch, err == io.EOF
		}
		batch = append(batch, message)
	}
	return batch, false
}

// process 在 MongoDB 持久化事件或拒绝记录后提交 Kafka offset。
func (c *Consumer) process(ctx context.Context, messages []kafka.Message) bool {
	batch := make([]delivery, len(messages))
	for i, message := range messages {
		batch[i] = parseDelivery(message)
	}
	if !c.retryPolicy.run(ctx, "catalog", func(op context.Context) error { return c.resolve(op, batch) }) {
		return false
	}
	if !c.retryPolicy.run(ctx, "event_store", func(op context.Context) error {
		// stage 可能更新拒绝原因，使用副本可避免失败时污染下一次重试。
		attempt := append([]delivery(nil), batch...)
		err := c.journal.stage(op, attempt, c.kafkaMode)
		if err == nil {
			batch = attempt
		}
		return err
	}) {
		return false
	}
	for _, d := range batch {
		if d.rejection != "" {
			slog.Warn("audit event rejected", "event_id", d.event.EventID, "partition", d.position.partition, "offset", d.position.offset, "reason", d.rejection)
		}
	}
	if c.kafkaMode && !c.retryPolicy.run(ctx, "commit", func(op context.Context) error {
		return c.reader.CommitMessages(op, messages...)
	}) {
		return false
	}
	return true
}
