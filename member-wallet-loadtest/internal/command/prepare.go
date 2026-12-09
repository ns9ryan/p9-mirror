package command

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"oa.98ent.com/p9/member-wallet-loadtest/internal/partition"
	"oa.98ent.com/p9/member-wallet-loadtest/internal/setup"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc"
)

// prepareConfig 测试钱包准备配置
type prepareConfig struct {
	currencyCode      string // 钱包结算币种
	walletCount       int    // 测试钱包数量
	walletConcurrency int    // 钱包准备并发数

	memberIDStart         int64 // 测试会员起始ID
	memberIDStartExplicit bool  // 是否手动指定起始ID

	partitionCount int // Kafka Topic 分区数量
}

// bind 绑定钱包准备参数
func (c *prepareConfig) bind(fs *flag.FlagSet) {
	fs.StringVar(&c.currencyCode, "currency-code", "USDT", "钱包结算币种")
	fs.IntVar(&c.walletCount, "wallets", 128, "测试钱包数量")
	fs.IntVar(&c.walletConcurrency, "wallet-concurrency", 20, "钱包准备并发数")
	fs.Int64Var(&c.memberIDStart, "member-id-start", 0, "测试会员起始ID, 不指定时自动分配")
	fs.IntVar(&c.partitionCount, "partitions", 32, "Kafka Topic 分区数量")
}

// validate 校验钱包准备参数
func (c *prepareConfig) validate() error {
	if strings.TrimSpace(c.currencyCode) == "" {
		return errors.New("currency code is required")
	}

	if c.walletCount <= 0 {
		return errors.New("wallet count must be greater than zero")
	}

	if c.walletConcurrency <= 0 {
		return errors.New("wallet concurrency must be greater than zero")
	}

	if c.partitionCount <= 0 {
		return errors.New("partition count must be greater than zero")
	}

	return nil
}

// prepareWallets 创建测试钱包并统计 Partition 分布
func prepareWallets(
	ctx context.Context,
	client memberwalletrpc.MemberWalletClient,
	rpc rpcConfig,
	cfg prepareConfig,
) ([]setup.Wallet, []int, time.Duration, error) {
	// 预留测试会员 ID, 避免不同测试批次重复使用
	memberIDStart, nextMemberIDStart, err := reserveMemberIDRange(
		memberIDStateFile,
		cfg.walletCount,           // 测试钱包数量
		cfg.memberIDStart,         // 测试会员起始ID
		cfg.memberIDStartExplicit, // 是否手动指定起始ID
	)
	if err != nil {
		return nil, nil, 0, err
	}

	cfg.memberIDStart = memberIDStart

	fmt.Printf("\n预留测试会员 ID: %d - %d\n", memberIDStart, nextMemberIDStart-1)
	fmt.Printf("下次自动起始 ID: %d\n", nextMemberIDStart)

	startedAt := time.Now()

	wallets, err := setup.PrepareWallets(ctx, client, setup.WalletConfig{
		OperatorCode:  rpc.operatorCode,      // 测试厅编码
		CurrencyCode:  cfg.currencyCode,      // 钱包结算币种
		MemberIDStart: cfg.memberIDStart,     // 测试会员起始ID
		Count:         cfg.walletCount,       // 测试钱包数量
		Concurrency:   cfg.walletConcurrency, // 钱包准备并发数
		Timeout:       rpc.timeout,           // 单次RPC请求超时时间
	})
	if err != nil {
		return nil, nil, 0, err
	}

	prepareElapsed := time.Since(startedAt)

	if len(wallets) != cfg.walletCount {
		return nil, nil, 0, fmt.Errorf(
			"prepared wallet count mismatch: expected=%d actual=%d",
			cfg.walletCount,
			len(wallets),
		)
	}

	walletGlobalIDs := make([]string, len(wallets))
	for i, w := range wallets {
		walletGlobalIDs[i] = w.WalletGlobalID
	}

	distribution, err := partition.Distribution(walletGlobalIDs, cfg.partitionCount)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("统计钱包 Partition 分布失败: %w", err)
	}

	return wallets, distribution, prepareElapsed, nil
}

// printPartitionDistribution 输出钱包 Partition 分布
func printPartitionDistribution(title string, distribution []int, showMissing bool) {
	covered := 0
	missing := make([]int, 0)

	fmt.Printf("\n%s:\n", title)

	for index, count := range distribution {
		fmt.Printf("Partition %02d: %d 个钱包\n", index, count)

		if count > 0 {
			covered++
		} else {
			missing = append(missing, index)
		}
	}

	fmt.Printf("\n分区覆盖: %d/%d\n", covered, len(distribution))

	if showMissing && len(missing) > 0 {
		fmt.Printf("未覆盖分区: %v\n", missing)
	}
}

// runPrepare 创建测试钱包并预热 Actor
func runPrepare(ctx context.Context, args []string) error {
	fs := newFlagSet("prepare")

	var rpc rpcConfig
	var cfg prepareConfig

	rpc.bind(fs)
	cfg.bind(fs)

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

	return rpc.withClient(ctx, func(client memberwalletrpc.MemberWalletClient) error {
		wallets, distribution, prepareElapsed, err := prepareWallets(ctx, client, rpc, cfg)
		if err != nil {
			return err
		}

		// 输出钱包准备结果
		fmt.Println("\n测试钱包准备完成")
		fmt.Printf("所属厅:         %s\n", rpc.operatorCode)
		fmt.Printf("钱包币种:       %s\n", cfg.currencyCode)
		fmt.Printf("钱包数量:       %d\n", len(wallets))
		fmt.Printf("准备并发数:     %d\n", cfg.walletConcurrency)
		fmt.Printf("准备耗时:       %s\n", prepareElapsed)

		// 输出首个钱包信息, 方便手动核对
		first := wallets[0]

		fmt.Println("\n首个测试钱包:")
		fmt.Printf("会员ID:         %d\n", first.MemberID)
		fmt.Printf("会员全局标识:   %s\n", first.MemberGlobalID)
		fmt.Printf("钱包全局标识:   %s\n", first.WalletGlobalID)
		fmt.Printf("钱包余额:       %d\n", first.Balance)
		fmt.Printf("钱包版本:       %d\n", first.Version)

		printPartitionDistribution("目标 Partition 分布", distribution, true)

		return nil
	})
}
