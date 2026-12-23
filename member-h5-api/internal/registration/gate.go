package registration

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/sync/semaphore"
	"golang.org/x/time/rate"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type GateConfig struct {
	// 每秒允许的请求数
	RateLimit float64

	// 突发请求容量
	Burst int

	// 最大同时执行的注册请求数
	MaxConcurrent int64

	// 等待并发许可的最长时间
	WaitTimeout time.Duration
}

type Gate struct {
	rate *rate.Limiter
	sem  *semaphore.Weighted

	waitTimeout time.Duration
}

func NewGate(cfg GateConfig) (*Gate, error) {
	if cfg.RateLimit <= 0 {
		return nil, fmt.Errorf("rate limit must be greater than zero")
	}
	if cfg.Burst <= 0 {
		return nil, fmt.Errorf("burst must be greater than zero")
	}
	if cfg.MaxConcurrent <= 0 {
		return nil, fmt.Errorf("max concurrent must be greater than zero")
	}
	if cfg.WaitTimeout <= 0 {
		return nil, fmt.Errorf("wait timeout must be greater than zero")
	}

	return &Gate{
		rate:        rate.NewLimiter(rate.Limit(cfg.RateLimit), cfg.Burst),
		sem:         semaphore.NewWeighted(cfg.MaxConcurrent),
		waitTimeout: cfg.WaitTimeout,
	}, nil
}

// Enter 获取注册许可：先限流，再获取并发许可。
func (g *Gate) Enter(ctx context.Context) error {
	// 第一步：令牌桶限流，超限直接拒绝。
	if !g.rate.Allow() {
		return status.Error(
			codes.ResourceExhausted,
			"too many registration requests",
		)
	}

	// 第二步：限制并发，最多等待指定时间。
	waitCtx, cancel := context.WithTimeout(ctx, g.waitTimeout)
	defer cancel()

	if err := g.sem.Acquire(waitCtx, 1); err != nil {
		// 请求自身已经取消或超时。
		if ctx.Err() != nil {
			return status.FromContextError(ctx.Err()).Err()
		}

		// 等待并发许可超时。
		return status.Error(
			codes.ResourceExhausted,
			"registration capacity exceeded",
		)
	}

	return nil
}

// Release 释放并发许可。
func (g *Gate) Release() {
	g.sem.Release(1)
}
