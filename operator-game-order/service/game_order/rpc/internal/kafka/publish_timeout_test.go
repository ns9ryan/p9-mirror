package kafka

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// timedProducer 模拟 Kafka 返回确认前的等待过程
type timedProducer struct {
	calls   int                         // 发送次数
	waitAck func(context.Context) error // 模拟等待确认
}

// ProduceSync 使用实际传入的发布上下文等待确认
func (p *timedProducer) ProduceSync(ctx context.Context, records ...*kgo.Record) kgo.ProduceResults {
	p.calls++
	return kgo.ProduceResults{{
		Record: records[0],     // 订单事件
		Err:    p.waitAck(ctx), // 模拟确认结果
	}}
}

// TestPublishAfterCallerTimeout 验证调用方超时不影响已开始的发布
func TestPublishAfterCallerTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		caller, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		p := &timedProducer{}
		p.waitAck = func(ctx context.Context) error {
			// 调用方已超时, 发布上下文仍应有效
			<-caller.Done()
			return ctx.Err()
		}

		_, err := NewPublisher(p).Publish(caller, newPublishEvent())
		if err != nil || p.calls != 1 {
			t.Fatalf("expected one confirmed publish, calls=%d err=%v", p.calls, err)
		}
	})
}

// TestPublishDeadline 验证发布超时且未收到确认时保留原始错误
func TestPublishDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &timedProducer{}
		p.waitAck = func(ctx context.Context) error {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) != publishTimeout {
				t.Fatalf("unexpected publish deadline: %v", deadline)
			}

			<-ctx.Done()
			return ctx.Err()
		}

		_, err := NewPublisher(p).Publish(t.Context(), newPublishEvent())
		if !errors.Is(err, ErrPublishUnknown) || !errors.Is(err, context.DeadlineExceeded) || p.calls != 1 {
			t.Fatalf("unexpected timeout result: calls=%d err=%v", p.calls, err)
		}
	})
}

// TestPublishLateAck 验证发布上下文超时后仍然接受成功确认
func TestPublishLateAck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &timedProducer{}
		p.waitAck = func(ctx context.Context) error {
			<-ctx.Done()
			return nil
		}

		_, err := NewPublisher(p).Publish(t.Context(), newPublishEvent())
		if err != nil || p.calls != 1 {
			t.Fatalf("late acknowledgement rejected: calls=%d err=%v", p.calls, err)
		}
	})
}
