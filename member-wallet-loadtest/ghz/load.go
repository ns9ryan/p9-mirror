package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// loadConfig ghz 持续负载测试配置
type loadConfig struct {
	protoFile string // 钱包 RPC Proto 文件路径

	targetTPS   int           // 目标请求速率
	duration    time.Duration // 持续压测时间
	concurrency int           // 最大并发请求数
	connections int           // gRPC 连接数量

	prepareOnly bool // 仅准备钱包及请求数据
}

// bind 绑定 ghz 压测参数
func (c *loadConfig) bind(fs *flag.FlagSet) {
	fs.StringVar(
		&c.protoFile,
		"proto",
		"../operator-wallet/service/member_wallet/rpc/proto/member_wallet.proto",
		"钱包 RPC Proto 文件路径",
	)

	fs.IntVar(&c.targetTPS, "tps", 1000, "目标请求速率, 0 表示不限速")
	fs.DurationVar(&c.duration, "duration", time.Minute, "持续压测时间")
	fs.IntVar(&c.concurrency, "concurrency", 20, "最大并发请求数")
	fs.IntVar(&c.connections, "connections", 1, "gRPC 连接数量")
	fs.BoolVar(&c.prepareOnly, "prepare-only", false, "仅准备测试钱包及请求数据")
}

// validate 校验 ghz 压测参数
func (c *loadConfig) validate() error {
	if c.targetTPS < 0 {
		return errors.New("target TPS must not be negative")
	}
	if c.duration <= 0 {
		return errors.New("duration must be greater than zero")
	}
	if c.concurrency <= 0 {
		return errors.New("concurrency must be greater than zero")
	}
	if c.connections <= 0 || c.connections > c.concurrency {
		return errors.New("connections must be between 1 and concurrency")
	}

	return nil
}

// checkEnvironment 检查 ghz 及 Proto 文件是否可用
func (c *loadConfig) checkEnvironment() (string, error) {
	// 查找 ghz 可执行程序
	executable, err := exec.LookPath("ghz")
	if err != nil {
		return "", fmt.Errorf("ghz executable not found: %w", err)
	}

	// 检查 Proto 文件是否存在并获取文件信息
	info, err := os.Stat(c.protoFile)
	if err != nil {
		return "", fmt.Errorf("check proto file: %w", err)
	}

	// 确保 Proto 路径指向普通文件, 而不是目录等其他类型
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("invalid proto file: %s", c.protoFile)
	}

	return executable, nil
}

// runLoad 启动 ghz 并保存本轮压测报告
func runLoad(ctx context.Context, executable string, dir string, rpc prepareConfig, cfg loadConfig) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	// 构建 ghz 命令参数
	args := []string{
		"--insecure",
		"--proto", cfg.protoFile,
		"--call", "member_wallet.MemberWallet/DepositCredit",
		"--data-file", filepath.Join(dir, "requests.json"),
		"--metadata-file", filepath.Join(dir, "metadata.json"),

		// 负载配置
		"--rps", strconv.Itoa(cfg.targetTPS),
		"--duration", cfg.duration.String(),
		"--concurrency", strconv.Itoa(cfg.concurrency),
		"--connections", strconv.Itoa(cfg.connections),

		// 请求超时及停止策略
		"--timeout", rpc.timeout.String(),
		"--duration-stop", "wait",

		// 报告格式
		"--format", "summary",

		rpc.address,
	}

	// 保存本轮压测报告
	reportPath := filepath.Join(dir, "summary.txt")

	report, err := os.Create(reportPath)
	if err != nil {
		return fmt.Errorf("create ghz report file: %w", err)
	}

	// 退出时关闭压测报告文件
	defer func() {
		if err := report.Close(); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "关闭压测报告文件失败: %v\n", err)
		}
	}()

	fmt.Println("\n========== 开始 ghz 持续负载测试 ==========")
	fmt.Printf("目标 TPS:       %d\n", cfg.targetTPS)
	fmt.Printf("持续时间:       %s\n", cfg.duration)
	fmt.Printf("最大并发数:     %d\n", cfg.concurrency)
	fmt.Printf("gRPC 连接数:    %d\n", cfg.connections)
	fmt.Printf("单笔金额:       %d\n", rpc.amount)
	fmt.Printf("请求超时:       %s\n", rpc.timeout)
	fmt.Printf("报告文件:       %s\n", reportPath)

	// 由 ghz 处理运行期间的中断信号及在途请求排空
	// 不使用 CommandContext, 避免 Context 取消时直接杀死 ghz 进程
	cmd := exec.Command(executable, args...)
	cmd.Stdout = io.MultiWriter(os.Stdout, report)
	cmd.Stderr = os.Stderr

	// 执行 ghz 压测
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("execute ghz: %w", err)
	}

	fmt.Printf("\n压测报告已保存: %s\n", reportPath)

	return ctx.Err()
}
