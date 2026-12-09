package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"
)

// prepareConfig 测试钱包及请求数据准备配置
type prepareConfig struct {
	address      string        // RPC 服务地址
	operatorCode string        // 测试厅编码
	timeout      time.Duration // 单次 RPC 请求超时时间

	currencyCode      string // 钱包结算币种
	walletCount       int    // 测试钱包数量
	walletConcurrency int    // 钱包准备并发数
	partitionCount    int    // Kafka Topic 分区数量

	amount int64 // 单笔入账金额
}

func main() {
	// 监听 Ctrl+C 中断信号
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}

		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run 解析参数并执行 ghz 压测
func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ghz", flag.ContinueOnError)

	var cfg prepareConfig
	var load loadConfig

	// RPC 配置
	fs.StringVar(&cfg.address, "addr", "", "钱包 RPC 服务地址")
	fs.StringVar(&cfg.operatorCode, "operator-code", "OP_034A80", "测试厅编码")
	fs.DurationVar(&cfg.timeout, "timeout", 5*time.Second, "单次 RPC 请求超时时间")

	// 钱包配置
	fs.StringVar(&cfg.currencyCode, "currency-code", "USDT", "钱包结算币种")
	fs.IntVar(&cfg.walletCount, "wallets", 128, "测试钱包数量")
	fs.IntVar(&cfg.walletConcurrency, "wallet-concurrency", 20, "钱包准备并发数")
	fs.IntVar(&cfg.partitionCount, "partitions", 32, "Kafka Topic 分区数量")

	// 资金操作配置
	fs.Int64Var(&cfg.amount, "amount", 1, "单笔入账金额, 币种最小单位")

	// 持续负载测试配置
	load.bind(fs)

	if err := fs.Parse(args); err != nil {
		return err
	}

	// 不允许存在未解析的位置参数
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}

	// 校验压测准备参数
	if err := cfg.validate(); err != nil {
		return err
	}
	if err := load.validate(); err != nil {
		return err
	}

	// 必须从项目根目录执行, 确保共用会员 ID 状态文件
	info, err := os.Stat("ghz")
	if err != nil || !info.IsDir() {
		return errors.New("please run from member-wallet-loadtest root directory")
	}

	// 正式压测前检查运行环境, 避免无效预留会员 ID
	var executable string

	if !load.prepareOnly {
		executable, err = load.checkEnvironment()
		if err != nil {
			return err
		}
	}

	// 创建测试钱包并生成本轮请求数据
	dir, err := prepare(ctx, cfg)
	if err != nil {
		return err
	}

	fmt.Printf("\n压测数据准备完成: %s\n", dir)

	// 仅准备模式不执行资金操作
	if load.prepareOnly {
		return nil
	}

	return runLoad(ctx, executable, dir, cfg, load)
}

// validate 校验压测准备参数
func (c prepareConfig) validate() error {
	if strings.TrimSpace(c.address) == "" {
		return errors.New("RPC address is required")
	}
	if c.operatorCode == "" || strings.TrimSpace(c.operatorCode) != c.operatorCode {
		return errors.New("invalid operator code")
	}
	if c.currencyCode == "" || strings.TrimSpace(c.currencyCode) != c.currencyCode {
		return errors.New("invalid currency code")
	}
	if c.timeout <= 0 {
		return errors.New("timeout must be greater than zero")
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
	if c.amount <= 0 {
		return errors.New("amount must be greater than zero")
	}

	return nil
}
