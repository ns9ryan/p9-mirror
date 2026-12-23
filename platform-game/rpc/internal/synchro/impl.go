package game_sync

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/game-connector/rpc/client/vendorgameservice"
	"oa.98ent.com/p9/platform-game/rpc/internal/config"
	"oa.98ent.com/p9/platform-game/rpc/internal/dao"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

// ===== 同步服务实现 =====

// SyncServiceImpl 同步服务实现
type SyncServiceImpl struct {
	mu                      sync.Mutex
	config                  config.Config
	DAOManager              *dao.Manager
	GameVendorGatewayClient vendorgameservice.VendorGameService
	categorySyncService     *CategorySyncService
	providerSyncService     *ProviderSyncService
	channelSyncService      *ChannelSyncService
	gameSyncService         *GameSyncService
}

// NewSyncServiceImpl 创建同步服务实现
func NewSyncServiceImpl(ctx context.Context, config config.Config, daoManager *dao.Manager, gameVendorClient vendorgameservice.VendorGameService) *SyncServiceImpl {
	return &SyncServiceImpl{
		config:                  config,
		DAOManager:              daoManager,
		GameVendorGatewayClient: gameVendorClient,
		categorySyncService:     NewCategorySyncService(ctx, config, daoManager),
		providerSyncService:     NewProviderSyncService(ctx, config, daoManager),
		channelSyncService:      NewChannelSyncService(ctx, config, daoManager),
		gameSyncService:         NewGameSyncService(ctx, config, daoManager),
	}
}

// Preview 预检查同步
func (s *SyncServiceImpl) Preview(ctx context.Context, req *platform_game.SyncPreviewRequest) (*platform_game.SyncPreviewResp, error) {
	logx.Infof("[Preview] ============ 开始预检查 ============\n")

	// 检查接收器和参数
	logx.Infof("[Preview] 📋 参数检查:\n")
	logx.Infof("[Preview]    - s (SyncServiceImpl): %v\n", s == nil)
	if s != nil {
		logx.Infof("[Preview]       - s.config: %v\n", s.config)
	}
	logx.Infof("[Preview]    - ctx: %v\n", ctx == nil)
	logx.Infof("[Preview]    - req: %v\n", req == nil)
	if req != nil {
		logx.Infof("[Preview]       - ObjectType: %s\n", req.ObjectType)
		logx.Infof("[Preview]       - Page: %d\n", req.Page)
		logx.Infof("[Preview]       - PageSize: %d\n", req.PageSize)
	}

	objectType := req.ObjectType
	logx.Infof("[Preview] 开始处理 %s 同步预检查\n", objectType)

	// 使用 ServiceContext 中的 GameVendorGatewayClient
	client := s.GameVendorGatewayClient

	// 根据对象类型选择对应的同步服务进行预检查
	logx.Infof("[Preview] 正在调用 %s 同步服务...\n", objectType)
	switch objectType {
	case "category":
		if s.categorySyncService == nil {
			return nil, fmt.Errorf("分类同步服务未初始化")
		}
		previewResp, _, err := s.categorySyncService.Preview(ctx, client, req)
		if previewResp != nil {
			logx.Infof("[Preview] [游戏分类同步] 预检查结果数量: %d", len(previewResp.Diffs))
		}
		return previewResp, err
	case "provider":
		if s.providerSyncService == nil {
			return nil, fmt.Errorf("提供商同步服务未初始化")
		}
		previewResp, _, err := s.providerSyncService.Preview(ctx, client, req)
		if previewResp != nil {
			logx.Infof("[Preview] [游戏提供商同步] 预检查结果数量: %d", len(previewResp.Diffs))
		}
		return previewResp, err
	case "channel":
		if s.channelSyncService == nil {
			return nil, fmt.Errorf("渠道同步服务未初始化")
		}
		previewResp, _, err := s.channelSyncService.Preview(ctx, client, req)
		if previewResp != nil {
			logx.Infof("[Preview] [游戏渠道同步] 预检查结果数量: %d", len(previewResp.Diffs))
		}
		return previewResp, err
	case "game":
		if s.gameSyncService == nil {
			return nil, fmt.Errorf("游戏同步服务未初始化")
		}
		previewResp, _, err := s.gameSyncService.Preview(ctx, client, req)
		if previewResp != nil {
			logx.Infof("[Preview] [游戏同步] 预检查结果数量: %d", len(previewResp.Diffs))
		}
		return previewResp, err
	default:
		return nil, fmt.Errorf("未知的对象类型: %s", objectType)
	}
}

// Run 执行同步操作
func (s *SyncServiceImpl) Run(ctx context.Context, objectType string, syncCols []string, localCheckpointID int64) (*platform_game.SyncRunResp, error) {
	// 加锁，确保同一时间仅有一个协程执行同步
	s.mu.Lock()
	defer s.mu.Unlock()

	// 使用 ServiceContext 中的 GameVendorGatewayClient
	client := s.GameVendorGatewayClient

	// 根据对象类型选择对应的同步服务进行同步
	switch objectType {
	case "category":
		if s.categorySyncService == nil {
			return nil, fmt.Errorf("分类同步服务未初始化")
		}
		err := s.categorySyncService.Run(ctx, client, syncCols, localCheckpointID)
		if err != nil {
			return nil, err
		}
	case "provider":
		if s.providerSyncService == nil {
			return nil, fmt.Errorf("提供商同步服务未初始化")
		}
		err := s.providerSyncService.Run(ctx, client, syncCols, localCheckpointID)
		if err != nil {
			return nil, err
		}
	case "channel":
		if s.channelSyncService == nil {
			return nil, fmt.Errorf("渠道同步服务未初始化")
		}
		err := s.channelSyncService.Run(ctx, client, syncCols, localCheckpointID)
		if err != nil {
			return nil, err
		}
	case "game":
		if s.gameSyncService == nil {
			return nil, fmt.Errorf("游戏同步服务未初始化")
		}
		err := s.gameSyncService.Run(ctx, client, syncCols, localCheckpointID)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("未知的对象类型: %s", objectType)
	}

	return &platform_game.SyncRunResp{CheckpointId: localCheckpointID}, nil
}

// SyncPageHandler 分页处理器
type SyncPageHandler struct {
	RemoteData  []interface{}
	LocalIndex  map[string]interface{}
	CompareFunc func(remoteItem interface{}, localIndex map[string]interface{}) *platform_game.SyncDiff
	PageSize    int64
	Page        int64
	SkipNoop    bool
}

// Handle 处理分页逻辑并返回预检查结果
func (h *SyncPageHandler) Handle(totalRemote, totalLocal int64) *platform_game.SyncPreviewResp {
	startTime := time.Now()
	logx.Infof("[Handle] ===== 开始处理分页逻辑 =====")

	result := &platform_game.SyncPreviewResp{
		Stats: &platform_game.SyncStats{
			RemoteTotal: int32(totalRemote),
			LocalTotal:  int32(totalLocal),
		},
		Diffs: make([]*platform_game.SyncDiff, 0),
	}

	count := 0
	// 当 Page=0 时，返回全量结果（不做分页）
	if h.Page == 0 {
		step1Start := time.Now()
		// 使用工作池处理并发，并发数为 10
		maxConcurrency := 10
		semaphore := make(chan struct{}, maxConcurrency)
		diffsChan := make(chan *platform_game.SyncDiff, len(h.RemoteData))
		var wg sync.WaitGroup

		// 启动并发处理
		for _, item := range h.RemoteData {
			wg.Add(1)
			go func(remoteItem interface{}) {
				defer wg.Done()
				semaphore <- struct{}{}        // 获取信号量
				defer func() { <-semaphore }() // 释放信号量

				diff := h.CompareFunc(remoteItem, h.LocalIndex)
				diffsChan <- diff
			}(item)
		}

		// 等待所有 goroutine 完成
		wg.Wait()
		close(diffsChan)
		logx.Infof("[Handle] for 循环处理 耗时: %v", time.Since(step1Start))

		// 收集结果并统计
		step2Start := time.Now()
		for diff := range diffsChan {
			// 统计各类型操作
			h.recordStats(result.Stats, diff)

			// 如果启用了跳过 noop，则不添加
			if h.SkipNoop && diff.Action == "noop" {
				continue
			}
			count++

			result.Diffs = append(result.Diffs, diff)
		}
		logx.Infof("[Handle] 结果收集与统计 耗时: %v", time.Since(step2Start))

		result.Stats.DiffTotal = int32(count)
		logx.Infof("[Handle] ===== 分页逻辑处理完成，总耗时: %v =====", time.Since(startTime))
		return result
	}

	// 计算分页范围
	limit := int(h.PageSize * h.Page)
	offset := limit - int(h.PageSize)

	// 使用工作池处理并发，并发数为 10
	step1Start := time.Now()
	maxConcurrency := 10
	semaphore := make(chan struct{}, maxConcurrency)
	diffsChan := make(chan struct {
		diff  *platform_game.SyncDiff
		index int
	}, len(h.RemoteData))
	var wg sync.WaitGroup

	// 启动并发处理
	for idx, item := range h.RemoteData {
		wg.Add(1)
		go func(index int, remoteItem interface{}) {
			defer wg.Done()
			semaphore <- struct{}{}        // 获取信号量
			defer func() { <-semaphore }() // 释放信号量

			diff := h.CompareFunc(remoteItem, h.LocalIndex)
			diffsChan <- struct {
				diff  *platform_game.SyncDiff
				index int
			}{diff: diff, index: index}
		}(idx, item)
	}

	// 等待所有 goroutine 完成
	wg.Wait()
	close(diffsChan)
	logx.Infof("[Handle] for 循环处理 耗时: %v", time.Since(step1Start))

	// 收集结果并统计
	step2Start := time.Now()
	for item := range diffsChan {
		diff := item.diff
		// 统计各类型操作
		h.recordStats(result.Stats, diff)

		// 如果启用了跳过 noop，则不计数
		if h.SkipNoop && diff.Action == "noop" {
			continue
		}

		count++

		// 在分页范围内添加差异项
		if count > offset && count <= limit {
			result.Diffs = append(result.Diffs, diff)
		}
	}
	logx.Infof("[Handle] 结果收集与统计 耗时: %v", time.Since(step2Start))

	result.Stats.DiffTotal = int32(count)
	logx.Infof("[Handle] ===== 分页逻辑处理完成，总耗时: %v =====", time.Since(startTime))
	return result
}

// recordStats 记录统计信息
func (h *SyncPageHandler) recordStats(stats *platform_game.SyncStats, diff *platform_game.SyncDiff) {
	switch diff.Action {
	case "create":
		stats.CreateTotal++
	case "update":
		stats.UpdateTotal++
	case "noop":
		stats.NoopTotal++
	}
}

func getValidSyncCols(localCols []string, syncCols []string) []string {
	validCols := make([]string, 0)
	for _, col := range localCols {
		for _, c := range syncCols {
			if c == col {
				validCols = append(validCols, col)
				break
			}
		}
	}
	return validCols
}

func GetUpdatedData(allColsData map[string]interface{}, syncCols []string) map[string]interface{} {
	localCols := make([]string, 0, len(allColsData))
	for col := range allColsData {
		localCols = append(localCols, col)
	}
	validCols := getValidSyncCols(localCols, syncCols)
	fmt.Println("validCols ===", validCols)
	updatedData := make(map[string]interface{})
	for _, col := range validCols {
		updatedData[col] = allColsData[col]
	}
	return updatedData
}

type Apply struct {
	Created int32
	Updated int32
	Deleted int32
	Failed  int32
	Skipped int32
}
