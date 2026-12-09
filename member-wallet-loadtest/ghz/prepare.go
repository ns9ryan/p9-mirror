package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"oa.98ent.com/p9/member-wallet-loadtest/internal/partition"
	"oa.98ent.com/p9/member-wallet-loadtest/internal/setup"
	"oa.98ent.com/p9/member-wallet-loadtest/internal/wallet"
)

// depositRequest ghz 存款请求模板
type depositRequest struct {
	OperationID    string `json:"operationId"`    // 资金操作唯一标识
	DepositOrderNo string `json:"depositOrderNo"` // 存款订单号
	MemberGlobalID string `json:"memberGlobalId"` // 会员全局标识
	CurrencyCode   string `json:"currencyCode"`   // 钱包结算币种
	Amount         string `json:"amount"`         // 单笔入账金额
}

// prepare 创建测试钱包并生成 ghz 压测数据
func prepare(ctx context.Context, cfg prepareConfig) (string, error) {
	// 创建 RPC 客户端
	client, err := wallet.NewClient(wallet.ClientConfig{
		Address:      cfg.address,      // RPC 服务地址
		OperatorCode: cfg.operatorCode, // 测试厅编码
	})
	if err != nil {
		return "", err
	}

	// 退出时关闭 RPC 连接
	defer func() {
		if err := client.Close(); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "关闭钱包 RPC 连接失败: %v\n", err)
		}
	}()

	// 检查 RPC 连通性
	pingCtx, cancel := context.WithTimeout(ctx, cfg.timeout)
	err = client.Ping(pingCtx)
	cancel()

	if err != nil {
		return "", err
	}

	fmt.Println("会员钱包 RPC 连接测试成功")

	// 预留本次使用的会员 ID
	start, next, err := reserveMemberIDRange(memberIDStateFile, cfg.walletCount)
	if err != nil {
		return "", err
	}

	fmt.Printf("\n预留测试会员 ID: %d - %d\n", start, next-1)
	fmt.Printf("下次自动起始 ID: %d\n", next)

	// 创建测试钱包并预热 Actor
	startedAt := time.Now()

	// 创建测试钱包并预热 Actor
	wallets, err := setup.PrepareWallets(
		ctx,
		client.MemberWallet(),
		setup.WalletConfig{
			OperatorCode:  cfg.operatorCode,      // 测试厅编码
			CurrencyCode:  cfg.currencyCode,      // 钱包结算币种
			MemberIDStart: start,                 // 测试会员起始 ID
			Count:         cfg.walletCount,       // 测试钱包数量
			Concurrency:   cfg.walletConcurrency, // 钱包准备并发数
			Timeout:       cfg.timeout,           // 单次 RPC 请求超时时间
		},
	)
	if err != nil {
		return "", err
	}
	if len(wallets) != cfg.walletCount {
		return "", fmt.Errorf("prepared wallet count mismatch: expected=%d actual=%d", cfg.walletCount, len(wallets))
	}

	fmt.Println("\n测试钱包准备完成")
	fmt.Printf("钱包数量:     %d\n", len(wallets))
	fmt.Printf("准备耗时:     %s\n", time.Since(startedAt))

	if err := printPartitionDistribution(wallets, cfg.partitionCount); err != nil {
		return "", err
	}

	// 为本轮测试生成独立的请求数据
	return writeRequestFiles(wallets, cfg.operatorCode, cfg.amount)
}

// printPartitionDistribution 统计并输出钱包分区分布
func printPartitionDistribution(wallets []setup.Wallet, partitionCount int) error {
	walletGlobalIDs := make([]string, len(wallets))

	for i, w := range wallets {
		walletGlobalIDs[i] = w.WalletGlobalID
	}

	// 统计测试钱包在各 Partition 上的分布数量
	distribution, err := partition.Distribution(walletGlobalIDs, partitionCount)
	if err != nil {
		return fmt.Errorf("统计钱包 Partition 分布失败: %w", err)
	}

	covered := 0

	fmt.Println("\n钱包 Partition 分布:")

	// 输出各分区的钱包数量, 并统计实际覆盖的分区数
	for index, count := range distribution {
		fmt.Printf("Partition %02d: %d 个钱包\n", index, count)

		if count > 0 {
			covered++
		}
	}

	fmt.Printf("\n分区覆盖: %d/%d\n", covered, len(distribution))

	return nil
}

// writeRequestFiles 生成本轮 ghz 请求及 Metadata 文件
func writeRequestFiles(wallets []setup.Wallet, operatorCode string, amount int64) (string, error) {
	// 构建存款请求模板
	requests := make([]depositRequest, len(wallets))
	amountValue := strconv.FormatInt(amount, 10)

	for i, w := range wallets {
		requests[i] = depositRequest{
			OperationID:    "{{.UUID}}",      // 由 ghz 动态生成资金操作唯一标识
			DepositOrderNo: "GHZ-{{.UUID}}",  // 由 ghz 动态生成存款订单号
			MemberGlobalID: w.MemberGlobalID, // 会员全局标识
			CurrencyCode:   w.CurrencyCode,   // 钱包结算币种
			Amount:         amountValue,      // 单笔入账金额
		}
	}

	// 每轮独立保存数据, 避免误用或覆盖其他批次
	dir, err := os.MkdirTemp("ghz", ".run-")
	if err != nil {
		return "", fmt.Errorf("create ghz run directory: %w", err)
	}

	if err := writeJSON(filepath.Join(dir, "requests.json"), requests); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}

	// 指定 RPC 请求所属的厅
	metadata := map[string]string{
		"x-operator-code": operatorCode,
	}

	// 将数据写入 JSON 文件
	if err := writeJSON(filepath.Join(dir, "metadata.json"), metadata); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}

	return dir, nil
}

// writeJSON 将数据写入 JSON 文件
func writeJSON(path string, data any) error {
	// 使用 4 个空格缩进, 方便人工查看 JSON 内容
	content, err := json.MarshalIndent(data, "", "    ")
	if err != nil {
		return fmt.Errorf("marshal JSON: %w", err)
	}

	if err := os.WriteFile(path, content, 0600); err != nil {
		return fmt.Errorf("write JSON file: %w", err)
	}

	return nil
}
