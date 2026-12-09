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

// TestLoadDepositStatistics 测试压测核心统计结果
func TestLoadDepositStatistics(t *testing.T) {
	cfg := loadDepositTestConfig()

	result, err := LoadDeposit(
		context.Background(),
		&loadDepositTestClient{},
		cfg,
	)
	if err != nil {
		t.Fatalf("load deposit failed: %v", err)
	}

	if result.StartedRequests == 0 {
		t.Fatal("expected started requests, got zero")
	}

	// 已发起请求数 = 成功数 + 失败数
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

	if result.LoadElapsed <= 0 {
		t.Fatal("expected positive load elapsed time")
	}

	// 整体成功 TPS 按包含请求排空的总耗时计算
	expectedTPS := float64(result.SuccessRequests) / result.TotalElapsed.Seconds()
	if result.ActualTPS != expectedTPS {
		t.Errorf("actual TPS mismatch: expected=%.2f actual=%.2f",
			expectedTPS, result.ActualTPS)
	}

	if result.TotalElapsed < result.LoadElapsed {
		t.Errorf("total elapsed is shorter than load elapsed: total=%s load=%s",
			result.TotalElapsed, result.LoadElapsed)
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

// TestLoadDepositSchedulerCapacity 测试压测工具自身的调度能力
func TestLoadDepositSchedulerCapacity(t *testing.T) {
	// 手动执行性能测试, 避免影响日常单元测试
	if testing.Short() {
		t.Skip("skip scheduler capacity test")
	}

	cfg := LoadDepositConfig{
		Wallets:     loadDepositTestWallets(128), // 模拟测试钱包
		Amount:      1,                           // 单笔入账金额
		TargetTPS:   1000,                        // 目标请求速率
		Duration:    60 * time.Second,            // 持续测试时间
		Concurrency: 500,                         // 最大并发请求数
		Timeout:     5 * time.Second,             // 单次 RPC 超时时间
	}

	// 模拟 RPC 直接返回成功, 排除网络和服务端处理的影响
	client := &loadDepositTestClient{}

	result, err := LoadDeposit(context.Background(), client, cfg)
	if err != nil {
		t.Fatalf("load deposit failed: %v", err)
	}

	expectedRequests := targetRequestCount(cfg.TargetTPS, cfg.Duration)
	missedRate := float64(result.SchedulerMissedRequests) / float64(expectedRequests) * 100

	fmt.Println("\n========== 调度能力测试结果 ==========")

	// 请求统计
	fmt.Printf("目标 TPS:          %d\n", result.TargetTPS)
	fmt.Printf("理论请求数:        %d\n", expectedRequests)
	fmt.Printf("实际发起请求数:    %d\n", result.StartedRequests)
	fmt.Printf("成功请求数:        %d\n", result.SuccessRequests)
	fmt.Printf("失败请求数:        %d\n", result.FailedRequests)

	// 调度与并发
	fmt.Printf("整体成功 TPS:      %.2f\n", result.ActualTPS)
	fmt.Printf("最大在途并发:      %d\n", result.MaxInFlight)
	fmt.Printf("并发受限跳过数:    %d\n", result.RejectedRequests)
	fmt.Printf("调度遗漏数:        %d\n", result.SchedulerMissedRequests)
	fmt.Printf("调度遗漏率:        %.2f%%\n", missedRate)

	// 请求延迟
	fmt.Printf("平均请求耗时:      %s\n", result.AvgLatency)
	fmt.Printf("P95 请求耗时:      %s\n", result.P95Latency)
	fmt.Printf("P99 请求耗时:      %s\n", result.P99Latency)

	// 测试耗时
	fmt.Printf("负载持续时间:      %s\n", result.LoadElapsed)
	fmt.Printf("测试总耗时:        %s\n", result.TotalElapsed)

	fmt.Println("======================================")

	if result.FailedRequests > 0 {
		t.Fatalf("unexpected failed requests: %d", result.FailedRequests)
	}
}
