package command

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"oa.98ent.com/p9/member-wallet-loadtest/internal/operation"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc"
)

// depositFlags 存款测试参数
type depositFlags struct {
	memberGlobalID string // 测试会员全局标识
	currencyCode   string // 钱包币种
	amount         int64  // 单笔入账金额
}

// bind 绑定存款测试参数
func (c *depositFlags) bind(fs *flag.FlagSet) {
	fs.StringVar(&c.memberGlobalID, "member-global-id", "", "测试会员全局唯一标识")
	fs.StringVar(&c.currencyCode, "currency-code", "USDT", "钱包结算币种")
	fs.Int64Var(&c.amount, "amount", 0, "存款金额, 币种最小单位")
}

// validate 校验存款测试参数
func (c *depositFlags) validate() error {
	if c.memberGlobalID == "" {
		return errors.New("member global ID is required")
	}

	if c.currencyCode == "" {
		return errors.New("currency code is required")
	}

	if c.amount <= 0 {
		return errors.New("amount must be greater than zero")
	}

	return nil
}

// config 转换为单笔存款测试配置
func (c *depositFlags) config(timeout time.Duration) operation.DepositConfig {
	return operation.DepositConfig{
		MemberGlobalID: c.memberGlobalID, // 测试会员全局标识
		CurrencyCode:   c.currencyCode,   // 钱包币种
		Amount:         c.amount,         // 入账金额, 币种最小单位
		Timeout:        timeout,          // 单次 RPC 超时时间
	}
}

// runDeposit 执行单笔存款测试
func runDeposit(ctx context.Context, args []string) error {
	fs := newFlagSet("deposit")

	var rpc rpcConfig
	var cfg depositFlags

	rpc.bind(fs)
	cfg.bind(fs)

	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := rpc.validate(); err != nil {
		return err
	}
	if err := cfg.validate(); err != nil {
		return err
	}

	return rpc.withClient(ctx, func(client memberwalletrpc.MemberWalletClient) error {
		result, err := operation.Deposit(ctx, client, cfg.config(rpc.timeout))
		if err != nil {
			if result.OperationID != "" {
				fmt.Println("\n单笔存款结果待核对")
				fmt.Printf("操作唯一标识:   %s\n", result.OperationID)
				fmt.Printf("存款订单号:     %s\n", result.OrderNo)
				fmt.Printf("操作前余额:     %d\n", result.BeforeBalance)
				fmt.Printf("操作前版本:     %d\n", result.BeforeVersion)
				fmt.Printf("本次测试耗时:   %s\n", result.Elapsed)

				fmt.Println("\n注意: 如果 RPC 超时或连接中断, 服务端可能已经处理请求")
				fmt.Println("请先根据 OperationID 或 OrderNo 查询流水, 确认是否入账, 不要直接更换标识重试")
			}

			return err
		}

		fmt.Println("\n单笔存款测试成功")
		fmt.Printf("操作唯一标识:   %s\n", result.OperationID)
		fmt.Printf("存款订单号:     %s\n", result.OrderNo)
		fmt.Printf("操作前余额:     %d\n", result.BeforeBalance)
		fmt.Printf("操作后余额:     %d\n", result.AfterBalance)
		fmt.Printf("操作前版本:     %d\n", result.BeforeVersion)
		fmt.Printf("操作后版本:     %d\n", result.AfterVersion)
		fmt.Printf("本次测试耗时:   %s\n", result.Elapsed)

		return nil
	})
}

// runConcurrent 执行同钱包并发存款测试
func runConcurrent(ctx context.Context, args []string) error {
	fs := newFlagSet("concurrent")

	var rpc rpcConfig
	var cfg depositFlags
	concurrency := fs.Int("concurrency", 20, "并发请求数量")

	rpc.bind(fs)
	cfg.bind(fs)

	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := rpc.validate(); err != nil {
		return err
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	if *concurrency <= 0 {
		return errors.New("concurrency must be greater than zero")
	}

	return rpc.withClient(ctx, func(client memberwalletrpc.MemberWalletClient) error {
		result, err := operation.ConcurrentDeposit(
			ctx,
			client,
			operation.ConcurrentDepositConfig{
				MemberGlobalID: cfg.memberGlobalID,
				CurrencyCode:   cfg.currencyCode,
				Amount:         cfg.amount,
				Concurrency:    *concurrency,
				Timeout:        rpc.timeout,
			},
		)
		if err != nil {
			return err
		}

		fmt.Println("\n同钱包并发存款测试结果")
		fmt.Printf("总请求数:       %d\n", result.TotalRequests)
		fmt.Printf("成功请求数:     %d\n", result.SuccessRequests)
		fmt.Printf("失败请求数:     %d\n", result.FailedRequests)

		fmt.Printf("操作前余额:     %d\n", result.BeforeBalance)
		fmt.Printf("操作后余额:     %d\n", result.AfterBalance)
		fmt.Printf("操作前版本:     %d\n", result.BeforeVersion)
		fmt.Printf("操作后版本:     %d\n", result.AfterVersion)

		fmt.Printf("余额校验通过:   %t\n", result.BalanceMatched)
		fmt.Printf("版本校验通过:   %t\n", result.VersionMatched)

		fmt.Printf("总耗时:         %s\n", result.Elapsed)
		fmt.Printf("平均请求耗时:   %s\n", result.AvgLatency)
		fmt.Printf("P95 请求耗时:   %s\n", result.P95Latency)
		fmt.Printf("最大请求耗时:   %s\n", result.MaxLatency)

		if len(result.Errors) > 0 {
			fmt.Println("\n失败请求:")
			for _, requestErr := range result.Errors {
				fmt.Println(requestErr)
			}
		}

		if result.FailedRequests > 0 {
			return fmt.Errorf(
				"%d concurrent requests failed; verify their OperationIDs and ledger records",
				result.FailedRequests,
			)
		}

		if !result.BalanceMatched || !result.VersionMatched {
			return errors.New("concurrent deposit result verification failed")
		}

		return nil
	})
}
