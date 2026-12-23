// 本文件负责Doris 待写队列的轮询、补写与完成确认。
package ingest

import (
	"context"
	"time"
)

type pendingJournal interface {
	unwritten(context.Context, int) ([]row, error)
	markWritten(context.Context, []row) error
}

type dorisBatchStore interface {
	checkIngest(context.Context) error
	writeBatch(context.Context, []row) error
}

// DorisBackfill 从已持久化的事件恢复 Doris 写入，不持有 Kafka Reader。
type DorisBackfill struct {
	journal     pendingJournal
	destination dorisBatchStore
	batchSize   int
	retryPolicy retryPolicy
}

// NewDorisBackfill 创建读取待写快照并补写 Doris 的 worker。
func NewDorisBackfill(journal *MongoEventStore, doris *Doris, settings Settings, maxRetryDelay time.Duration) *DorisBackfill {
	return &DorisBackfill{journal: journal, destination: doris, batchSize: settings.BatchSize,
		retryPolicy: newRetryPolicy(settings, maxRetryDelay)}
}

// Run 持续处理 MongoDB 中的待写记录，空闲时降低轮询频率。
func (w *DorisBackfill) Run(ctx context.Context) {
	if !w.retryPolicy.run(ctx, "doris_probe", w.destination.checkIngest) {
		return
	}
	for ctx.Err() == nil {
		var pending []row
		if !w.retryPolicy.run(ctx, "recover", func(op context.Context) error {
			var err error
			pending, err = w.journal.unwritten(op, w.batchSize)
			return err
		}) || !w.writeBatch(ctx, pending) {
			return
		}
		if len(pending) == 0 {
			wait(ctx, time.Second)
		}
	}
}

// writeBatch 在 Doris 确认写入后，才将首写记录标记为已完成。
func (w *DorisBackfill) writeBatch(ctx context.Context, pending []row) bool {
	if len(pending) == 0 {
		return true
	}
	return w.retryPolicy.run(ctx, "doris", func(op context.Context) error { return w.destination.writeBatch(op, pending) }) &&
		w.retryPolicy.run(ctx, "mark_written", func(op context.Context) error { return w.journal.markWritten(op, pending) })
}
