// 本文件负责Kafka 发布并发控制和停止流程。
package svc

import (
	"context"
	"sync"

	"github.com/segmentio/kafka-go"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type kafkaPublisher struct {
	writer *kafka.Writer
	slots  chan struct{}
	mu     sync.Mutex
	active sync.WaitGroup
	closed bool
}

// WriteMessages 在并发额度内发布消息，停止期间拒绝新请求。
func (p *kafkaPublisher) WriteMessages(ctx context.Context, messages ...kafka.Message) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return status.Error(codes.Unavailable, "ingest is draining")
	}
	select {
	case p.slots <- struct{}{}:
		p.active.Add(1)
		p.mu.Unlock()
	default:
		p.mu.Unlock()
		return status.Error(codes.ResourceExhausted, "Kafka publisher is saturated")
	}
	defer func() { <-p.slots; p.active.Done() }()
	return p.writer.WriteMessages(ctx, messages...)
}

// stop 拒绝新发布并等待已开始的请求结束。
func (p *kafkaPublisher) stop() <-chan struct{} {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	done := make(chan struct{})
	go func() {
		p.active.Wait()
		close(done)
	}()
	return done
}
