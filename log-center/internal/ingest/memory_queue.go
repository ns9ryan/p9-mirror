// 本文件负责内存模式下的有界摄取队列。
package ingest

import (
	"context"
	"io"
	"sync"

	"github.com/segmentio/kafka-go"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// MemoryQueue 用有缓冲的 channel 保存待处理事件。剩余容量不足时，整批拒绝并返回 ResourceExhausted。
type MemoryQueue struct {
	mu       sync.Mutex
	messages chan kafka.Message
	closed   bool
}

// NewMemoryQueue 创建容量固定的事件缓冲队列。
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

// FetchMessage 从内存队列取下一条事件，排空后返回 EOF。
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

// Close 关闭内存队列的写入口，允许读取方排空已有消息。
func (q *MemoryQueue) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.closed = true
		close(q.messages)
	}
}
