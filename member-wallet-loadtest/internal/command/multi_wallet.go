package command

import (
	"context"
	"errors"
	"fmt"

	"oa.98ent.com/p9/member-wallet-loadtest/internal/operation"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc"
)

// runMultiWallet 执行多钱包并发存款测试
func runMultiWallet(ctx context.Context, args []string) error {
	fs := newFlagSet("multi-wallet")

	var rpc rpcConfig
	var cfg prepareConfig

	var amount int64
	var concurrency int

	rpc.bind(fs)
	cfg.bind(fs)

	fs.Int64Var(&amount, "amount", 0, "单笔存款金额, 币种最小单位")
	fs.IntVar(&concurrency, "concurrency", 20, "最大并发请求数")

	if err := parseFlags(fs, args); err != nil {
		return err
	}

	cfg.memberIDStartExplicit = flagWasSet(fs, "member-id-start")

	if err := rpc.validate(); err != nil {
		return err
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	if amount <= 0 {
		return errors.New("amount must be greater than zero")
	}
	if concurrency <= 0 {
		return errors.New("concurrency must be greater than zero")
	}

	return rpc.withClient(ctx, func(client memberwalletrpc.MemberWalletClient) error {
		// 准备不同会员的钱包并预热 Actor
		wallets, distribution, prepareElapsed, err := prepareWallets(ctx, client, rpc, cfg)
		if err != nil {
			return err
		}

		fmt.Println("\n测试钱包准备完成")
		fmt.Printf("所属厅:         %s\n", rpc.operatorCode)
		fmt.Printf("钱包币种:       %s\n", cfg.currencyCode)
		fmt.Printf("钱包数量:       %d\n", len(wallets))
		fmt.Printf("准备并发数:     %d\n", cfg.walletConcurrency)
		fmt.Printf("准备耗时:       %s\n", prepareElapsed)

		printPartitionDistribution("钱包 Partition 分布", distribution, false)

		// 正式开始多钱包并发测试
		fmt.Println("\n开始多钱包并发存款测试")

		result, err := operation.MultiWalletDeposit(
			ctx,
			client,
			operation.MultiWalletDepositConfig{
				Wallets:     wallets,
				Amount:      amount,
				Concurrency: concurrency,
				Timeout:     rpc.timeout,
			},
		)
		if err != nil {
			return err
		}

		fmt.Println("\n多钱包并发存款测试结果")
		fmt.Printf("总钱包数:       %d\n", result.TotalRequests)
		fmt.Printf("成功请求数:     %d\n", result.SuccessRequests)
		fmt.Printf("失败请求数:     %d\n", result.FailedRequests)
		fmt.Printf("未执行请求数:   %d\n", result.SkippedRequests)

		fmt.Printf("最大并发数:     %d\n", min(concurrency, len(wallets)))

		fmt.Printf("总耗时:         %s\n", result.Elapsed)
		fmt.Printf("实际 TPS:       %.2f\n", result.TPS)

		fmt.Printf("平均请求耗时:   %s\n", result.AvgLatency)
		fmt.Printf("P50 请求耗时:   %s\n", result.P50Latency)
		fmt.Printf("P95 请求耗时:   %s\n", result.P95Latency)
		fmt.Printf("P99 请求耗时:   %s\n", result.P99Latency)
		fmt.Printf("最大请求耗时:   %s\n", result.MaxLatency)

		if len(result.Errors) > 0 {
			fmt.Println("\n失败请求:")
			for _, requestErr := range result.Errors {
				fmt.Println(requestErr)
			}
		}

		if result.FailedRequests > 0 || result.SkippedRequests > 0 {
			return fmt.Errorf(
				"multi-wallet test incomplete: failed=%d skipped=%d; verify failed requests by OperationID and OrderNo",
				result.FailedRequests,
				result.SkippedRequests,
			)
		}

		return nil
	})
}
