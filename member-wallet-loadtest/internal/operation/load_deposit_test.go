package operation

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"

	"oa.98ent.com/p9/member-wallet-loadtest/internal/setup"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/depositpb"
)

// loadDepositTestClient 模拟钱包 RPC 客户端
type loadDepositTestClient struct {
	memberwalletrpc.MemberWalletClient

	deposit func(
		context.Context,
		*depositpb.DepositCreditRequest,
	) (*depositpb.DepositCreditResponse, error)
}

var _ memberwalletrpc.MemberWalletClient = (*loadDepositTestClient)(nil)

// DepositCredit 模拟存款 RPC
func (c *loadDepositTestClient) DepositCredit(
	ctx context.Context,
	req *depositpb.DepositCreditRequest,
	_ ...grpc.CallOption,
) (*depositpb.DepositCreditResponse, error) {
	if c.deposit == nil {
		return &depositpb.DepositCreditResponse{}, nil
	}

	return c.deposit(ctx, req)
}

// loadDepositTestWallets 创建测试钱包
func loadDepositTestWallets(count int) []setup.Wallet {
	wallets := make([]setup.Wallet, count)

	for i := range wallets {
		wallets[i] = setup.Wallet{
			MemberID:       int64(i + 1),
			MemberGlobalID: fmt.Sprintf("member-%d", i+1),
			CurrencyCode:   "USDT",
		}
	}

	return wallets
}

// loadDepositTestConfig 创建默认测试配置
func loadDepositTestConfig() LoadDepositConfig {
	return LoadDepositConfig{
		Wallets:     loadDepositTestWallets(4),
		Amount:      100,
		TargetTPS:   1000,
		Duration:    20 * time.Millisecond,
		Concurrency: 4,
		Timeout:     time.Second,
	}
}

// TestTargetRequestCount 测试理论请求数量计算
func TestTargetRequestCount(t *testing.T) {
	tests := []struct {
		name      string
		targetTPS int
		duration  time.Duration
		want      int64
	}{
		{
			name:      "2000 TPS for 60 seconds",
			targetTPS: 2000,
			duration:  60 * time.Second,
			want:      120000,
		},
		{
			name:      "3 TPS for 500 milliseconds",
			targetTPS: 3,
			duration:  500 * time.Millisecond,
			want:      2,
		},
		{
			name:      "1 TPS for 1 nanosecond",
			targetTPS: 1,
			duration:  time.Nanosecond,
			want:      1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := targetRequestCount(tt.targetTPS, tt.duration)

			if got != tt.want {
				t.Fatalf("expected %d requests, got %d", tt.want, got)
			}
		})
	}
}

// TestLoadDepositRequestAccounting 测试请求数量统计关系
func TestLoadDepositRequestAccounting(t *testing.T) {
	cfg := loadDepositTestConfig()

	result, err := LoadDeposit(
		context.Background(),
		&loadDepositTestClient{},
		cfg,
	)
	if err != nil {
		t.Fatalf("load deposit failed: %v", err)
	}

	// 理论请求数应与配置一致
	if result.ExpectedRequests != 20 {
		t.Fatalf("expected 20 requests, got %d", result.ExpectedRequests)
	}

	// 理论请求数 = 实际调度数 + 调度遗漏数
	if got := result.ScheduledRequests + result.SchedulerMissedRequests; got != result.ExpectedRequests {
		t.Errorf("request scheduling mismatch: expected=%d actual=%d",
			result.ExpectedRequests, got)
	}

	// 调度数 = 提交数 + 并发受限跳过数
	if got := result.DispatchedRequests + result.RejectedRequests; got != result.ScheduledRequests {
		t.Errorf("dispatch mismatch: scheduled=%d actual=%d",
			result.ScheduledRequests, got)
	}

	// 提交数 = 已发起数 + 停止时未发起数
	if got := result.StartedRequests + result.SkippedBeforeStartRequests; got != result.DispatchedRequests {
		t.Errorf("started request mismatch: dispatched=%d actual=%d",
			result.DispatchedRequests, got)
	}

	// 已发起数 = 成功数 + 失败数
	if got := result.SuccessRequests + result.FailedRequests; got != result.StartedRequests {
		t.Errorf("request result mismatch: started=%d actual=%d",
			result.StartedRequests, got)
	}

	// 实际最大并发不能超过配置
	if result.MaxInFlight > cfg.Concurrency {
		t.Errorf("max in-flight exceeded concurrency: max=%d concurrency=%d",
			result.MaxInFlight, cfg.Concurrency)
	}

	if result.SuccessRequests == 0 {
		t.Fatal("expected successful requests, got zero")
	}
}

// TestLoadDepositAllowsSameWalletConcurrency
// 测试只有一个钱包时, 是否允许多个请求同时在途
func TestLoadDepositAllowsSameWalletConcurrency(t *testing.T) {
	cfg := loadDepositTestConfig()
	cfg.Wallets = loadDepositTestWallets(1)
	cfg.Concurrency = 3
	cfg.Duration = 100 * time.Millisecond

	entered := make(chan string, cfg.Concurrency)
	release := make(chan struct{})

	var (
		active      atomic.Int32
		maxActive   atomic.Int32
		releaseOnce sync.Once
	)

	releaseAll := func() {
		releaseOnce.Do(func() {
			close(release)
		})
	}
	defer releaseAll()

	client := &loadDepositTestClient{
		deposit: func(
			ctx context.Context,
			req *depositpb.DepositCreditRequest,
		) (*depositpb.DepositCreditResponse, error) {
			current := active.Add(1)

			for {
				previous := maxActive.Load()

				if current <= previous || maxActive.CompareAndSwap(previous, current) {
					break
				}
			}

			entered <- req.GetMemberGlobalId()

			select {
			case <-release:
			case <-ctx.Done():
				active.Add(-1)
				return nil, ctx.Err()
			}

			active.Add(-1)

			return &depositpb.DepositCreditResponse{}, nil
		},
	}

	type outcome struct {
		result LoadDepositResult
		err    error
	}

	startedAt := time.Now()
	done := make(chan outcome, 1)

	go func() {
		result, err := LoadDeposit(context.Background(), client, cfg)
		done <- outcome{result: result, err: err}
	}()

	// 等待三个请求同时进入 RPC
	for range cfg.Concurrency {
		select {
		case memberGlobalID := <-entered:
			if memberGlobalID != cfg.Wallets[0].MemberGlobalID {
				t.Fatalf("unexpected wallet: %s", memberGlobalID)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for concurrent requests")
		}
	}

	// 等待负载调度结束
	if wait := time.Until(startedAt.Add(cfg.Duration + 20*time.Millisecond)); wait > 0 {
		time.Sleep(wait)
	}

	releaseAll()

	got := <-done

	if got.err != nil {
		t.Fatalf("load deposit failed: %v", got.err)
	}

	if actualMax := maxActive.Load(); actualMax != int32(cfg.Concurrency) {
		t.Errorf("expected %d concurrent requests, got %d", cfg.Concurrency, actualMax)
	}

	if got.result.MaxInFlight != cfg.Concurrency {
		t.Errorf("expected max in-flight %d, got %d",
			cfg.Concurrency, got.result.MaxInFlight)
	}

	if got.result.SuccessRequests != int64(cfg.Concurrency) {
		t.Errorf("expected %d successful requests, got %d",
			cfg.Concurrency, got.result.SuccessRequests)
	}
}

// TestLoadDepositCancellationDoesNotCancelStartedRPC
// 测试停止调度时, 已经发起的 RPC 不会被立即取消
func TestLoadDepositCancellationDoesNotCancelStartedRPC(t *testing.T) {
	cfg := loadDepositTestConfig()
	cfg.Concurrency = 1
	cfg.Duration = time.Second

	entered := make(chan struct{}, 1)
	rpcCanceled := make(chan struct{}, 1)
	release := make(chan struct{})

	var releaseOnce sync.Once

	releaseAll := func() {
		releaseOnce.Do(func() {
			close(release)
		})
	}
	defer releaseAll()

	client := &loadDepositTestClient{
		deposit: func(
			ctx context.Context,
			_ *depositpb.DepositCreditRequest,
		) (*depositpb.DepositCreditResponse, error) {
			entered <- struct{}{}

			select {
			case <-ctx.Done():
				rpcCanceled <- struct{}{}
				return nil, ctx.Err()

			case <-release:
				return &depositpb.DepositCreditResponse{}, nil
			}
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type outcome struct {
		result LoadDepositResult
		err    error
	}

	done := make(chan outcome, 1)

	go func() {
		result, err := LoadDeposit(ctx, client, cfg)
		done <- outcome{result: result, err: err}
	}()

	// 确认 RPC 已经开始执行
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("RPC did not start")
	}

	// 取消负载测试上下文
	cancel()

	// 已发起的 RPC 不应立即收到取消信号
	select {
	case <-rpcCanceled:
		t.Fatal("started RPC was unexpectedly canceled")

	case <-time.After(20 * time.Millisecond):
	}

	// 允许 RPC 正常完成
	releaseAll()

	var got outcome

	select {
	case got = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("load deposit did not stop")
	}

	if !errors.Is(got.err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", got.err)
	}

	if got.result.StartedRequests != 1 {
		t.Errorf("expected 1 started request, got %d",
			got.result.StartedRequests)
	}

	if got.result.SuccessRequests != 1 {
		t.Errorf("expected 1 successful request, got %d",
			got.result.SuccessRequests)
	}
}

// TestLoadDepositRPCTimeout 测试单次 RPC 超时统计
func TestLoadDepositRPCTimeout(t *testing.T) {
	cfg := loadDepositTestConfig()
	cfg.Concurrency = 1
	cfg.Duration = 10 * time.Millisecond
	cfg.Timeout = 30 * time.Millisecond

	client := &loadDepositTestClient{
		deposit: func(
			ctx context.Context,
			_ *depositpb.DepositCreditRequest,
		) (*depositpb.DepositCreditResponse, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}

	result, err := LoadDeposit(
		context.Background(),
		client,
		cfg,
	)
	if err != nil {
		t.Fatalf("load deposit failed: %v", err)
	}

	if result.StartedRequests != 1 {
		t.Errorf("expected 1 started request, got %d", result.StartedRequests)
	}

	if result.FailedRequests != 1 {
		t.Errorf("expected 1 failed request, got %d", result.FailedRequests)
	}

	if result.SuccessRequests != 0 {
		t.Errorf("expected 0 successful requests, got %d", result.SuccessRequests)
	}
}
