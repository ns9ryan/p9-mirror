package command

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"oa.98ent.com/p9/member-wallet-loadtest/internal/wallet"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc"
)

const usage = `会员钱包压力测试工具

用法:
  member-wallet-loadtest <command> [flags]

命令:
  ping          检查 RPC 连通性
  prepare       准备测试钱包
  deposit       单笔存款测试
  concurrent    同钱包并发存款测试
  multi-wallet  多钱包并发存款测试
  load          持续负载测试
  help          显示命令帮助

示例:
  member-wallet-loadtest ping -addr 127.0.0.1:39005
  member-wallet-loadtest multi-wallet -wallets 5000 -concurrency 500
  member-wallet-loadtest load -tps 2000 -duration 60s -concurrency 500
`

// Run 解析并执行指定命令
func Run(ctx context.Context, args []string) error {
	if ctx == nil {
		return errors.New("command: nil context")
	}

	if len(args) == 0 {
		_, _ = fmt.Fprint(os.Stdout, usage)
		return nil
	}

	switch args[0] {
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(os.Stdout, usage)
		return nil
	case "ping":
		return runPing(ctx, args[1:])
	case "prepare":
		return runPrepare(ctx, args[1:])
	case "deposit":
		return runDeposit(ctx, args[1:])
	case "concurrent":
		return runConcurrent(ctx, args[1:])
	case "multi-wallet":
		return runMultiWallet(ctx, args[1:])
	case "load":
		return runLoad(ctx, args[1:])
	default:
		return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
	}
}

// newFlagSet 创建独立的命令参数解析器
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	fs.Usage = func() {
		_, _ = fmt.Fprintf(fs.Output(), "用法: %s [参数]\n\n参数:\n", name)
		fs.PrintDefaults()
	}

	return fs
}

// parseFlags 解析命令参数并检查多余的位置参数
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() > 0 {
		return fmt.Errorf("%s: unexpected arguments: %s", fs.Name(), strings.Join(fs.Args(), " "))
	}

	return nil
}

// flagWasSet 判断命令行是否显式指定了参数
func flagWasSet(fs *flag.FlagSet, name string) bool {
	found := false

	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})

	return found
}

// rpcConfig 钱包 RPC 公共配置
type rpcConfig struct {
	address      string        // RPC 服务地址
	operatorCode string        // 测试厅编码
	timeout      time.Duration // 单次 RPC 请求超时时间
}

// bind 绑定公共 RPC 参数
func (c *rpcConfig) bind(fs *flag.FlagSet) {
	fs.StringVar(&c.address, "addr", "", "钱包 RPC 服务地址")
	fs.StringVar(&c.operatorCode, "operator-code", "OP_034A80", "测试厅编码")
	fs.DurationVar(&c.timeout, "timeout", 5*time.Second, "单次 RPC 请求超时时间")
}

// validate 校验公共 RPC 参数
func (c *rpcConfig) validate() error {
	if strings.TrimSpace(c.address) == "" {
		return errors.New("RPC address is required")
	}

	if c.timeout <= 0 {
		return errors.New("timeout must be greater than zero")
	}

	return nil
}

// withClient 创建 RPC 客户端, 检查连通性并执行测试
func (c *rpcConfig) withClient(ctx context.Context, fn func(memberwalletrpc.MemberWalletClient) error) error {
	client, err := wallet.NewClient(wallet.ClientConfig{
		Address:      c.address,
		OperatorCode: c.operatorCode,
	})
	if err != nil {
		return err
	}

	defer func() {
		if err := client.Close(); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "关闭钱包 RPC 连接失败: %v\n", err)
		}
	}()

	// 正式执行测试前检查 RPC 连通性
	pingCtx, cancel := context.WithTimeout(ctx, c.timeout)
	err = client.Ping(pingCtx)
	cancel()

	if err != nil {
		return err
	}

	fmt.Println("会员钱包 RPC 连接测试成功")

	return fn(client.MemberWallet())
}

// runPing 检查钱包 RPC 服务是否可访问
func runPing(ctx context.Context, args []string) error {
	fs := newFlagSet("ping")

	var rpc rpcConfig
	rpc.bind(fs)

	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := rpc.validate(); err != nil {
		return err
	}

	return rpc.withClient(ctx, func(memberwalletrpc.MemberWalletClient) error {
		return nil
	})
}
