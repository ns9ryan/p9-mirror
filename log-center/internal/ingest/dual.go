package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/segmentio/kafka-go"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"oa.98ent.com/p9/log-center/internal/catalog"
)

// MemoryQueue 用有缓冲的 channel 保存待处理事件。剩余容量不足时，整批拒绝并返回 ResourceExhausted。
type MemoryQueue struct {
	mu       sync.Mutex
	messages chan kafka.Message
	closed   bool
}

func NewMemoryQueue(capacity int) *MemoryQueue {
	return &MemoryQueue{messages: make(chan kafka.Message, capacity)}
}

// WriteMessages 在同一把锁下检查剩余容量并写入整批，避免并发上报只写入部分事件。
func (q *MemoryQueue) WriteMessages(ctx context.Context, messages ...kafka.Message) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if q.closed {
		return status.Error(codes.Unavailable, "ingest is draining")
	}
	if len(messages) > cap(q.messages)-len(q.messages) {
		return status.Error(codes.ResourceExhausted, "ingest queue is full")
	}
	for _, m := range messages {
		m.Key, m.Value = append([]byte(nil), m.Key...), append([]byte(nil), m.Value...)
		q.messages <- m
	}
	return nil
}

func (q *MemoryQueue) FetchMessage(ctx context.Context) (kafka.Message, error) {
	select {
	case <-ctx.Done():
		return kafka.Message{}, ctx.Err()
	case m, ok := <-q.messages:
		if !ok {
			return m, io.EOF
		}
		return m, nil
	}
}

// CommitMessages 满足 Reader 接口。内存队列在取出消息时就消费了该消息，无需提交 offset。
func (q *MemoryQueue) CommitMessages(context.Context, ...kafka.Message) error { return nil }

func (q *MemoryQueue) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.closed = true
		close(q.messages)
	}
}

// eventJournal 保存首写事件和 Doris 补写进度。
type eventJournal interface {
	existing(context.Context, []int64) (map[int64]bool, error)
	stage(context.Context, []delivery, bool) ([]row, error)
	unwritten(context.Context, int) ([]row, error)
	markWritten(context.Context, []row) error
}

// DualConsumer 从 Kafka 或内存队列读取审计事件，并写入 MongoDB 和 Doris。
type DualConsumer struct {
	reader        Reader
	kafkaMode     bool
	journal       eventJournal
	doris         batchStore
	directory     catalog.Loader
	settings      Settings
	maxRetryDelay time.Duration
}

func NewDualConsumer(reader Reader, kafkaMode bool, journal *MongoEventStore, doris *Doris, directory catalog.Loader, settings Settings, maxRetryDelay time.Duration) *DualConsumer {
	return &DualConsumer{reader: reader, kafkaMode: kafkaMode, journal: journal, doris: doris, directory: directory, settings: settings, maxRetryDelay: maxRetryDelay}
}

// Run 定期补写 Doris 待处理记录，并处理新收到的事件。
// 停止 Kafka 拉取后，workCtx 仍允许已接收的批次完成写入和 offset 提交。
func (c *DualConsumer) Run(fetchCtx, workCtx context.Context) {
	recoveryAt := time.Now()
	for workCtx.Err() == nil && fetchCtx.Err() == nil {
		if !time.Now().Before(recoveryAt) {
			if !c.recover(workCtx) {
				return
			}
			recoveryAt = time.Now().Add(time.Second)
		}
		idleCtx, cancel := context.WithDeadline(fetchCtx, recoveryAt)
		first, err := c.reader.FetchMessage(idleCtx)
		idleErr := idleCtx.Err()
		cancel()
		if err != nil {
			if err == io.EOF || fetchCtx.Err() != nil {
				return
			}
			if idleErr == nil {
				wait(fetchCtx, c.settings.RetryDelay)
			}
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
func (c *DualConsumer) collect(ctx context.Context, first kafka.Message) ([]kafka.Message, bool) {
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

// process 校验并补充事件字段，先写 MongoDB，再写 Doris。Kafka 模式在两步都成功后提交 offset。
func (c *DualConsumer) process(ctx context.Context, messages []kafka.Message) bool {
	batch := make([]delivery, len(messages))
	for i, message := range messages {
		batch[i] = parseDelivery(message)
	}
	if !c.retry(ctx, "catalog", func(op context.Context) error { return c.resolve(op, batch) }) {
		return false
	}
	var pending []row
	if !c.retry(ctx, "event_store", func(op context.Context) error {
		// stage 可能更新事件的拒绝原因，使用副本可避免事务失败时污染下一次重试。
		attempt := append([]delivery(nil), batch...)
		var err error
		pending, err = c.journal.stage(op, attempt, c.kafkaMode)
		if err == nil {
			batch = attempt
		}
		return err
	}) {
		return false
	}
	for _, d := range batch {
		if d.rejection != "" {
			slog.Warn("audit event rejected", "event_id", d.event.EventID, "partition", d.message.Partition, "offset", d.message.Offset, "reason", d.rejection)
		}
	}
	if !c.writeDoris(ctx, pending) {
		return false
	}
	if c.kafkaMode && !c.retry(ctx, "commit", func(op context.Context) error {
		return c.reader.CommitMessages(op, messages...)
	}) {
		return false
	}
	return true
}

// resolve 批量查询审计目录，补充分类和目标字段，并标记无法入库的事件。
func (c *DualConsumer) resolve(ctx context.Context, batch []delivery) error {
	ids := make([]int64, 0, len(batch))
	seen := make(map[int64]bool)
	for _, d := range batch {
		id := d.event.EventID
		if id > 0 && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	existing := make(map[int64]bool)
	if len(ids) != 0 {
		var err error
		existing, err = c.journal.existing(ctx, ids)
		if err != nil {
			return err
		}
	}
	seen = make(map[int64]bool)
	ids = ids[:0]
	for _, d := range batch {
		id := d.event.CatalogID
		if d.rejection == "" && !existing[d.event.EventID] && id > 0 && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	var entries map[int64]catalog.Entry
	if len(ids) > 0 {
		var err error
		entries, err = c.directory.Lookup(ctx, ids)
		if err != nil {
			return err
		}
	}
	byAction := make(map[catalog.ActionRef]catalog.Entry)
	for _, entry := range entries {
		byAction[catalog.ActionRef{Source: entry.Source, ActionKey: entry.ActionKey}] = entry
	}
	var refs []catalog.ActionRef
	seenActions := make(map[catalog.ActionRef]bool)
	for _, d := range batch {
		r := d.event
		if d.rejection != "" || existing[r.EventID] || r.CatalogID != 0 || r.CatalogAction == "" {
			continue
		}
		ref := catalog.ActionRef{Source: r.Source, ActionKey: r.CatalogAction}
		if _, ok := byAction[ref]; !ok && !seenActions[ref] {
			seenActions[ref] = true
			refs = append(refs, ref)
		}
	}
	if len(refs) > 0 {
		loader, ok := c.directory.(catalog.ActionLoader)
		if !ok {
			return errors.New("catalog action lookup unavailable")
		}
		loaded, err := loader.LookupActions(ctx, refs)
		if err != nil {
			return err
		}
		for ref, entry := range loaded {
			byAction[ref] = entry
		}
	}

	for i := range batch {
		d := &batch[i]
		r := &d.event
		if d.rejection != "" {
			continue
		}
		if existing[r.EventID] {
			// 由首写记录处理重放，保留事件原有的目录信息。
			continue
		}
		if r.CatalogID > 0 || r.CatalogAction != "" {
			entry, ok := entries[r.CatalogID]
			if r.CatalogID == 0 {
				entry, ok = byAction[catalog.ActionRef{Source: r.Source, ActionKey: r.CatalogAction}]
			}
			if !ok || !entry.Enabled || entry.Source != r.Source || entry.EventType != r.EventType ||
				(r.CatalogAction != "" && entry.ActionKey != r.CatalogAction) {
				d.rejection = "catalog_mismatch"
				continue
			}
			r.Classification = &entry.Classification
			r.Classification.DescriptionKey = r.DescriptionKey
			r.ActionKey, r.MenuCode, r.ModuleCode = optionalCode(entry.ActionKey), optionalCode(entry.MenuCode), optionalCode(entry.ModuleCode)
		}
		c.settings.Enrichment.apply(r)
		if r.Classification != nil && !r.applyTargetRule() {
			d.rejection = "invalid_catalog_ingest_rule"
			continue
		}
		for _, field := range []*json.RawMessage{&r.Payload, &r.BeforeSnapshot, &r.AfterSnapshot} {
			if bytes.Equal(*field, []byte("null")) {
				*field = nil
			}
		}
		if !validStorage(*r) {
			d.rejection = "invalid_storage_fields"
		}
	}
	return nil
}

func validStorage(r row) bool {
	if r.Classification != nil {
		raw, err := json.Marshal(r.Classification)
		if err != nil || !validJSONB(raw) || r.Classification.ActionKey == "" || r.Classification.ActionName == "" {
			return false
		}
	}
	detail := r.detail()
	for _, value := range []string{r.SiteCode, rawString(r.ActionKey), rawString(r.MenuCode), rawString(r.ModuleCode)} {
		if len(value) > 128 || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return false
		}
	}
	for _, value := range []string{detail.DescriptionKey, rawString(detail.ActionName)} {
		if utf8.RuneCountInString(value) > 255 || strings.ContainsRune(value, 0) {
			return false
		}
	}
	for _, raw := range []json.RawMessage{r.Payload, r.BeforeSnapshot, r.AfterSnapshot, detail.Location} {
		if len(raw) > 0 && !validJSONB(raw) {
			return false
		}
	}
	return true
}

// validJSONB 提前拦截 PostgreSQL JSONB 无法存储的 NUL 字符和超出 numeric 范围的数字。
func validJSONB(raw json.RawMessage) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return true
		}
		if err != nil {
			return false
		}
		switch value := token.(type) {
		case string:
			if strings.ContainsRune(value, 0) {
				return false
			}
		case json.Number:
			mantissa, exponent, hasExponent := strings.Cut(strings.ToLower(value.String()), "e")
			offset := 0
			if hasExponent {
				var err error
				offset, err = strconv.Atoi(exponent)
				if err != nil || offset < -200000 || offset > 200000 {
					return false
				}
			}
			whole, frac, _ := strings.Cut(strings.TrimPrefix(mantissa, "-"), ".")
			digits := strings.TrimLeft(whole+frac, "0")
			beforeDecimal := len(digits) - len(frac) + offset
			if len(frac)-offset > 16383 || beforeDecimal > 131072 && digits != "" {
				return false
			}
		}
	}
}

// recover 从 PostgreSQL 读取待处理记录，补写 Doris。
func (c *DualConsumer) recover(ctx context.Context) bool {
	var pending []row
	if !c.retry(ctx, "recover", func(op context.Context) error {
		var err error
		pending, err = c.journal.unwritten(op, c.settings.BatchSize)
		return err
	}) {
		return false
	}
	return c.writeDoris(ctx, pending)
}

// writeDoris 在 Doris 确认写入后，才将首写记录标记为已完成。
func (c *DualConsumer) writeDoris(ctx context.Context, pending []row) bool {
	if len(pending) == 0 {
		return true
	}
	return c.retry(ctx, "doris", func(op context.Context) error { return c.doris.writeBatch(op, pending) }) &&
		c.retry(ctx, "mark_written", func(op context.Context) error { return c.journal.markWritten(op, pending) })
}

// retry 为每次尝试设置超时，并按有上限的指数退避重试，直到成功或外层上下文结束。
func (c *DualConsumer) retry(ctx context.Context, stage string, operation func(context.Context) error) bool {
	delay := c.settings.RetryDelay
	for ctx.Err() == nil {
		op, cancel := context.WithTimeout(ctx, c.settings.OperationTimeout)
		err := operation(op)
		cancel()
		if err == nil {
			return true
		}
		slog.Warn("audit ingest retry", "stage", stage, "error_code", databaseErrorCode(err))
		wait(ctx, delay)
		delay += min(delay, c.maxRetryDelay-delay)
	}
	return false
}
