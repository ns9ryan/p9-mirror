package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"oa.98ent.com/p9/member-wallet-loadtest/internal/operation"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc"
)

// runLoad 执行持续负载测试
func runLoad(ctx context.Context, args []string) error {
	fs := newFlagSet("load")

	var rpc rpcConfig
	var wallets prepareConfig

	var amount int64
	var targetTPS int
	var duration time.Duration
	var concurrency int

	rpc.bind(fs)
	wallets.bind(fs)

	fs.Int64Var(&amount, "amount", 0, "单笔存款金额, 币种最小单位")
	fs.IntVar(&targetTPS, "tps", 1000, "目标请求速率")
	fs.DurationVar(&duration, "duration", time.Minute, "持续测试时间")
	fs.IntVar(&concurrency, "concurrency", 20, "最大并发请求数")

	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := rpc.validate(); err != nil {
		return err
	}
	if err := wallets.validate(); err != nil {
		return err
	}
	if amount <= 0 {
		return errors.New("amount must be greater than zero")
	}
	if targetTPS <= 0 {
		return errors.New("target TPS must be greater than zero")
	}
	if time.Second/time.Duration(targetTPS) <= 0 {
		return errors.New("target TPS exceeds timer resolution")
	}
	if duration <= 0 {
		return errors.New("duration must be greater than zero")
	}
	if concurrency <= 0 {
		return errors.New("concurrency must be greater than zero")
	}

	return rpc.withClient(ctx, func(client memberwalletrpc.MemberWalletClient) error {
		// 准备测试钱包并预热 Actor
		prepared, distribution, prepareElapsed, err := prepareWallets(
			ctx,
			client,
			rpc,
			wallets,
		)
		if err != nil {
			return err
		}

		fmt.Println("\n测试钱包准备完成")
		fmt.Printf("钱包数量:       %d\n", len(prepared))
		fmt.Printf("钱包准备耗时:   %s\n", prepareElapsed)

		printPartitionDistribution("钱包 Partition 分布", distribution, false)

		fmt.Println("\n开始持续负载测试")
		fmt.Printf("目标 TPS:       %d\n", targetTPS)
		fmt.Printf("持续时间:       %s\n", duration)
		fmt.Printf("最大并发数:     %d\n", min(concurrency, len(prepared)))
		fmt.Printf("单笔金额:       %d\n", amount)

		result, loadErr := operation.LoadDeposit(
			ctx,
			client,
			operation.LoadDepositConfig{
				Wallets:     prepared,    // 测试钱包池
				Amount:      amount,      // 单笔入账金额
				TargetTPS:   targetTPS,   // 目标请求速率
				Duration:    duration,    // 持续时间
				Concurrency: concurrency, // 最大并发请求数
				Timeout:     rpc.timeout, // 单次 RPC 超时时间
			},
		)

		// 即使测试中断或出现 RPC 错误, 也先输出已有统计
		printLoadResult(result)

		if loadErr != nil {
			return loadErr
		}

		if result.FailedRequests > 0 {
			return fmt.Errorf("load test completed with %d failed requests", result.FailedRequests)
		}

		return nil
	})
}

// printLoadResult 输出持续负载测试结果
func printLoadResult(result operation.LoadDepositResult) {
	fmt.Println("\n持续负载测试结果")

	// 请求数量
	fmt.Printf("理论请求数:       %d\n", result.ExpectedRequests)
	fmt.Printf("调度请求数:       %d\n", result.ScheduledRequests)
	fmt.Printf("调度遗漏数:       %d\n", result.SchedulerMissedRequests)
	fmt.Printf("并发受限跳过数:   %d\n", result.RejectedRequests)
	fmt.Printf("停止时未发起数:   %d\n", result.SkippedBeforeStartRequests)
	fmt.Printf("实际发起数:       %d\n", result.StartedRequests)

	// 执行结果
	fmt.Printf("成功请求数:       %d\n", result.SuccessRequests)
	fmt.Printf("失败请求数:       %d\n", result.FailedRequests)
	fmt.Printf("最大在途并发:     %d\n", result.MaxInFlight)

	// 吞吐量
	fmt.Printf("目标 TPS:         %d\n", result.TargetTPS)
	fmt.Printf("调度 TPS:         %.2f\n", result.ScheduledTPS)
	fmt.Printf("Worker 接收 TPS:  %.2f\n", result.DispatchedTPS)
	fmt.Printf("整体成功 TPS:     %.2f\n", result.ActualTPS)

	// 测试耗时
	fmt.Printf("负载持续时间:     %s\n", result.LoadElapsed)
	fmt.Printf("总耗时(含排空):   %s\n", result.TotalElapsed)

	// 请求延迟
	fmt.Printf("平均请求耗时:     %s\n", result.AvgLatency)
	fmt.Printf("P50 请求耗时:     %s\n", result.P50Latency)
	fmt.Printf("P95 请求耗时:     %s\n", result.P95Latency)
	fmt.Printf("P99 请求耗时:     %s\n", result.P99Latency)
	fmt.Printf("最大请求耗时:     %s\n", result.MaxLatency)
}
