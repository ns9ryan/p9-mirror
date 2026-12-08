package operation

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/depositpb"

	"oa.98ent.com/p9/member-wallet-loadtest/internal/setup"
)

// LoadDepositConfig 持续存款负载测试配置
type LoadDepositConfig struct {
	Wallets     []setup.Wallet // 测试钱包池
	Amount      int64          // 单笔入账金额
	TargetTPS   int            // 目标请求速率
	Duration    time.Duration  // 持续时间
	Concurrency int            // 最大并发请求数
	Timeout     time.Duration  // 单次 RPC 超时时间
}

// LoadDepositResult 持续存款负载测试结果
type LoadDepositResult struct {
	TargetTPS int // 目标 TPS

	ExpectedRequests        int64 // 理论请求数
	ScheduledRequests       int64 // 调度器处理的请求数
	SchedulerMissedRequests int64 // 调度器遗漏的请求数
	DispatchedRequests      int64 // 实际提交给 Worker 的请求数
	RejectedRequests        int64 // 因并发容量不足而跳过的请求数

	StartedRequests int64 // 已发起 RPC 的请求数
	SuccessRequests int64 // 成功请求数
	FailedRequests  int64 // 失败请求数
	MaxInFlight     int   // 实际最大在途请求数

	LoadElapsed  time.Duration // 负载调度时间
	TotalElapsed time.Duration // 包含在途请求排空的总耗时

	ScheduledTPS  float64 // 调度 TPS
	DispatchedTPS float64 // 实际发起 TPS
	ActualTPS     float64 // 实际成功 TPS

	AvgLatency time.Duration // 平均请求耗时
	P50Latency time.Duration // P50 请求耗时
	P95Latency time.Duration // P95 请求耗时
	P99Latency time.Duration // P99 请求耗时
	MaxLatency time.Duration // 最大请求耗时
}

// LoadDeposit 按指定速率持续执行不同钱包的存款操作
func LoadDeposit(ctx context.Context, client memberwalletrpc.MemberWalletClient, cfg LoadDepositConfig) (LoadDepositResult, error) {
	// 检查配置是否合法 ========================================================
	if ctx == nil {
		return LoadDepositResult{}, errors.New("load deposit: nil context")
	}
	if client == nil {
		return LoadDepositResult{}, errors.New("load deposit: nil RPC client")
	}
	if err := ctx.Err(); err != nil {
		return LoadDepositResult{}, err
	}
	if len(cfg.Wallets) == 0 {
		return LoadDepositResult{}, errors.New("load deposit: wallets are required")
	}
	if cfg.Amount <= 0 {
		return LoadDepositResult{}, errors.New("load deposit: amount must be greater than zero")
	}
	if cfg.TargetTPS <= 0 {
		return LoadDepositResult{}, errors.New("load deposit: target TPS must be greater than zero")
	}
	if cfg.Duration <= 0 {
		return LoadDepositResult{}, errors.New("load deposit: duration must be greater than zero")
	}
	if cfg.Concurrency <= 0 {
		return LoadDepositResult{}, errors.New("load deposit: concurrency must be greater than zero")
	}
	if cfg.Timeout <= 0 {
		return LoadDepositResult{}, errors.New("load deposit: timeout must be greater than zero")
	}

	// 计算请求间隔和理论请求数量 ========================================================

	// 将目标 TPS 转换为请求间隔
	interval := time.Second / time.Duration(cfg.TargetTPS)
	if interval <= 0 {
		return LoadDepositResult{}, errors.New("load deposit: target TPS exceeds timer resolution")
	}

	// 计算指定速率和时长对应的理论请求数
	targetRequests := targetRequestCount(cfg.TargetTPS, cfg.Duration)
	if targetRequests <= 0 {
		return LoadDepositResult{}, errors.New("load deposit: duration is too short")
	}

	// 确定实际并发数, 创建两个 Channel ========================================================

	// 并发数不能超过钱包数量
	concurrency := min(cfg.Concurrency, len(cfg.Wallets))

	// 存放等待 Worker 执行的钱包任务
	jobs := make(chan setup.Wallet, concurrency)

	// 同时限制已排队和正在执行的请求
	slots := make(chan struct{}, concurrency)

	// 请求统计由 Worker 并发更新
	var (
		statsMu      sync.Mutex      // 请求统计互斥锁
		started      int64           // 已发起的 RPC 请求数
		succeeded    int64           // RPC 成功请求数
		failed       int64           // RPC 失败请求数
		inFlight     int             // 当前正在执行的 RPC 请求数
		maxInFlight  int             // 实际最大同时执行的 RPC 请求数
		totalLatency time.Duration   // 所有请求的总耗时
		latencies    []time.Duration // 每个请求的耗时, 用于计算延迟分位数
	)

	var wg sync.WaitGroup
	wg.Add(concurrency)

	// 启动固定数量的 Worker
	for range concurrency {
		go func() {
			defer wg.Done()

			for w := range jobs {
				operationID := uuid.NewString()
				orderNo := "LOADTEST-" + uuid.NewString()

				requestStartedAt := time.Now()

				statsMu.Lock()
				started++
				inFlight++

				if inFlight > maxInFlight {
					maxInFlight = inFlight
				}
				statsMu.Unlock()

				rpcCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)

				_, err := client.DepositCredit(rpcCtx, &depositpb.DepositCreditRequest{
					MemberGlobalId: w.MemberGlobalID, // 会员全局唯一标识
					OperationId:    operationID,      // 钱包操作唯一标识, UUID
					DepositOrderNo: orderNo,          // 存款订单号
					CurrencyCode:   w.CurrencyCode,   // 订单币种编码
					Amount:         cfg.Amount,       // 入账金额, 币种最小单位
				})

				cancel()

				elapsed := time.Since(requestStartedAt)

				statsMu.Lock()
				inFlight--
				totalLatency += elapsed
				latencies = append(latencies, elapsed)

				if err != nil {
					failed++
				} else {
					succeeded++
				}
				statsMu.Unlock()

				// 请求结束后释放一个并发位置
				<-slots
			}
		}()
	}

	// 调度统计由当前 Goroutine 独占
	var (
		scheduled   int64 // 调度器处理的请求总数
		dispatched  int64 // 成功提交给 Worker 的请求数
		rejected    int64 // 因并发容量不足而跳过的请求数
		walletIndex int   // 当前选取的钱包索引
	)

	// 调度一个请求, 不允许超过最大在途容量
	dispatch := func() {
		scheduled++

		select {
		// 占用一个并发位置
		case slots <- struct{}{}:
			jobs <- cfg.Wallets[walletIndex]
			walletIndex = (walletIndex + 1) % len(cfg.Wallets) // 钱包索引向后移动一位, 最后一位会回到第一位索引
			dispatched++

		default:
			rejected++
		}
	}

	startedAt := time.Now()

	ticker := time.NewTicker(interval)
	timer := time.NewTimer(cfg.Duration)

	// 第一笔请求立即发出
	dispatch()

	loadElapsed := cfg.Duration
	var stopErr error

	running := true

	// 按固定间隔调度请求, 直到测试时间结束或上下文取消
	for running {
		select {
		case <-ticker.C:
			if err := ctx.Err(); err != nil {
				stopErr = err
				loadElapsed = time.Since(startedAt)
				running = false
				continue
			}

			// 测试时间已结束
			if time.Since(startedAt) >= cfg.Duration {
				running = false
				continue
			}

			// 当前处理的请求总数小于理论请求数时, 才发起调度
			if scheduled < targetRequests {
				dispatch()
			}

		case <-timer.C:
			loadElapsed = cfg.Duration
			running = false

		case <-ctx.Done():
			stopErr = ctx.Err()
			loadElapsed = min(time.Since(startedAt), cfg.Duration)

			running = false
		}
	}

	ticker.Stop()
	timer.Stop()

	// 停止产生新请求, 等待已提交的请求完成
	close(jobs)
	wg.Wait()

	totalElapsed := time.Since(startedAt)

	// 生成最终统计结果
	statsMu.Lock()

	result := LoadDepositResult{
		TargetTPS: cfg.TargetTPS, // 目标 TPS

		ExpectedRequests:   targetRequestCount(cfg.TargetTPS, loadElapsed), // 理论请求数
		ScheduledRequests:  scheduled,                                      // 调度器处理的请求数
		DispatchedRequests: dispatched,                                     // 实际提交给 Worker 的请求数
		RejectedRequests:   rejected,                                       // 因并发容量不足而跳过的请求数

		StartedRequests: started,     // 已发起 RPC 的请求数
		SuccessRequests: succeeded,   // 成功请求数
		FailedRequests:  failed,      // 失败请求数
		MaxInFlight:     maxInFlight, // 实际最大在途请求数

		LoadElapsed:  loadElapsed,  // 负载调度时间
		TotalElapsed: totalElapsed, // 包含在途请求排空的总耗时
	}

	// 计算理论请求数与实际调度数的差额
	if result.ExpectedRequests > scheduled {
		result.SchedulerMissedRequests = result.ExpectedRequests - scheduled
	}

	// 统计吞吐量
	if loadElapsed > 0 {
		seconds := loadElapsed.Seconds()

		result.ScheduledTPS = float64(scheduled) / seconds
		result.DispatchedTPS = float64(dispatched) / seconds
		result.ActualTPS = float64(succeeded) / seconds
	}

	// 统计请求延迟
	if len(latencies) > 0 {
		slices.Sort(latencies)

		result.AvgLatency = totalLatency / time.Duration(len(latencies)) // 平均请求耗时
		result.P50Latency = latencyPercentile(latencies, 50)             // P50 请求耗时
		result.P95Latency = latencyPercentile(latencies, 95)             // P95 请求耗时
		result.P99Latency = latencyPercentile(latencies, 99)             // P99 请求耗时
		result.MaxLatency = latencies[len(latencies)-1]                  // 最大请求耗时
	}

	statsMu.Unlock()

	if stopErr == nil {
		stopErr = ctx.Err()
	}

	return result, stopErr
}

// targetRequestCount 计算指定速率和时长对应的理论请求数
func targetRequestCount(targetTPS int, duration time.Duration) int64 {
	tps := int64(targetTPS)

	// 将持续时间拆分为完整秒数和不足一秒的剩余时间（纳秒）
	seconds := int64(duration / time.Second)
	remainder := int64(duration % time.Second)

	// int64 最大值，用于防止计算结果溢出
	const maxInt64 = int64(^uint64(0) >> 1)

	// 检查完整秒数乘以 TPS 是否会发生溢出
	if seconds > maxInt64/tps {
		return maxInt64
	}

	// 计算完整秒数对应的理论请求数
	whole := seconds * tps

	// 计算不足一秒部分对应的请求数，向上取整
	fractionProduct := remainder * tps
	fraction := (fractionProduct + int64(time.Second) - 1) / int64(time.Second)

	// 检查两部分请求数相加是否会发生溢出
	if whole > maxInt64-fraction {
		return maxInt64
	}

	// 返回完整秒数和剩余时间对应的理论请求总数
	return whole + fraction
}
