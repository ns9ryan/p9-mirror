package game_sync

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/game-connector/rpc/client/vendorgameservice"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/config"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/dao"
	"oa.98ent.com/p9/platform-game/rpc/internal/utils"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

// ===== 游戏同步服务 =====

// GameSyncService 游戏同步服务
type GameSyncService struct {
	DAOManager    *dao.Manager
	config        config.Config
	progressQueue *ProgressQueue
	logx.Logger
}

// NewGameSyncService 创建游戏同步服务
func NewGameSyncService(ctx context.Context, config config.Config, daoManager *dao.Manager) *GameSyncService {
	return &GameSyncService{
		DAOManager:    daoManager,
		config:        config,
		progressQueue: NewProgressQueue(daoManager),
		Logger:        logx.WithContext(ctx),
	}
}

// Preview 预检查游戏同步
func (s *GameSyncService) Preview(ctx context.Context, client vendorgameservice.VendorGameService, req *platform_game.SyncPreviewRequest) (*platform_game.SyncPreviewResp, *RemoteGameResponse, error) {
	startTime := time.Now()
	s.Infof("[游戏预检查] ===== 开始预检查 =====")

	// 获取远程游戏数据
	step1Start := time.Now()
	remoteResp, err := s.getRemoteGame(ctx, client)
	if err != nil {
		s.Errorf("[游戏预检查] 获取远程数据失败: %v", err)
		return nil, nil, err
	}
	s.Infof("[游戏预检查] 步骤1-获取远程数据 耗时: %v", time.Since(step1Start))

	// 获取本地游戏数据
	step2Start := time.Now()
	local, localIndex, err := s.fetchLocal(ctx)
	if err != nil {
		s.Errorf("[游戏预检查] 获取本地数据失败: %v", err)
		return nil, nil, err
	}
	s.Infof("[游戏预检查] 步骤2-获取本地数据 耗时: %v", time.Since(step2Start))

	// 转换为接口切片
	step3Start := time.Now()
	remoteItems := make([]interface{}, len(remoteResp.Data))
	for i, v := range remoteResp.Data {
		remoteItems[i] = v
	}

	// 转换本地索引为接口类型
	localIndexInterface := make(map[string]interface{})
	for k, v := range localIndex {
		localIndexInterface[k] = v
	}
	s.Infof("[游戏预检查] 步骤3-数据转换 耗时: %v", time.Since(step3Start))

	pageSize := int64(0)
	page := int64(0)
	skipNoop := false
	if req != nil {
		pageSize = req.PageSize
		page = req.Page
		skipNoop = req.IsSkip
	}

	// 创建分页处理器
	step4Start := time.Now()
	handler := &SyncPageHandler{
		RemoteData: remoteItems,
		LocalIndex: localIndexInterface,
		CompareFunc: func(item interface{}, localIndex map[string]interface{}) *platform_game.SyncDiff {
			remoteGame := item.(*vendorgameservice.GameInfo)
			localIdx := make(map[string]*ent.Game)
			for k, v := range localIndex {
				localIdx[k] = v.(*ent.Game)
			}
			return s.compareAll(remoteGame, localIdx, nil)
		},
		PageSize: pageSize,
		Page:     page,
		SkipNoop: skipNoop,
	}
	s.Infof("[游戏预检查] 步骤4-创建处理器 耗时: %v", time.Since(step4Start))

	// 处理分页逻辑
	step5Start := time.Now()
	result := handler.Handle(int64(len(remoteResp.Data)), int64(len(local)))
	s.Infof("[游戏预检查] 步骤5-分页处理 耗时: %v", time.Since(step5Start))

	s.Infof("[游戏预检查] ===== 预检查完成，总耗时: %v =====", time.Since(startTime))

	return result, remoteResp, nil
}

// validateForeignKeys 验证游戏的外键（分类、厂商、渠道是否存在）
// 返回对应的本地ID，如果外键不存在则返回错误
func (s *GameSyncService) validateRequiredTables(ctx context.Context) error {
	count, err := s.DAOManager.GameCategory.GetGameCategoryCount(ctx)
	if err != nil {
		return err
	}
	if count == 0 {
		s.Errorf("[游戏同步] 本地分类表为空，无法执行游戏同步")
		return fmt.Errorf("本地分类表为空，无法执行游戏同步")
	}

	count, err = s.DAOManager.GameProvider.GetGameProviderCount(ctx)
	if err != nil {
		return err
	}
	if count == 0 {
		s.Errorf("[游戏同步] 本地厂商表为空，无法执行游戏同步")
		return fmt.Errorf("本地厂商表为空，无法执行游戏同步")
	}

	count, err = s.DAOManager.GameChannel.GetGameChannelCount(ctx)
	if err != nil {
		return err
	}
	if count == 0 {
		s.Errorf("[游戏同步] 本地渠道表为空，无法执行游戏同步")
		return fmt.Errorf("本地渠道表为空，无法执行游戏同步")
	}

	return nil
}

// 处理游戏数据的创建和更新（从 Run 提取的业务逻辑）
func (s *GameSyncService) processGameDataWithProgress(ctx context.Context, remoteData []*vendorgameservice.GameInfo, applyResult *Apply, syncCols []string, checkpointID int64) error {
	// 使用信号量控制并发数为10
	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup
	var mu sync.Mutex // 保护共享数据：counterMap、createList、applyResult

	counterMap := make(map[int64]int) // 用于记录每个 source_id 的计数，确保唯一性
	createList := make([]*ent.GameCreate, 0, len(remoteData))

	// 为每个游戏创建一个处理任务
	for idx, remoteGame := range remoteData {
		wg.Add(1)
		go func(remoteGame *vendorgameservice.GameInfo, index int) {
			defer wg.Done()

			// 获取信号量
			sem <- struct{}{}
			defer func() { <-sem }()

			// 检查重复ID
			mu.Lock()
			if counterMap[remoteGame.Id] > 0 {
				s.Errorf("[游戏同步] 检测到重复的远程游戏ID: %d, 计数器: %d, 跳过处理", remoteGame.Id, counterMap[remoteGame.Id])
				applyResult.Failed++
				mu.Unlock()
				return
			}
			// 更新计数器
			counterMap[remoteGame.Id]++
			mu.Unlock()

			// 添加日志记录远程数据
			s.Infof("[游戏同步] 处理游戏: Code=%s, Id=%d, CatId=%d, VenId=%d, ChanId=%d (索引: %d)",
				remoteGame.Code, remoteGame.Id, remoteGame.CatId, remoteGame.VenId, remoteGame.ChanId, index)
			// 检查本地是否存在该游戏（使用上游游戏ID）
			GameRecord, GameRecordErr := s.DAOManager.Game.GetGameByCode(ctx, remoteGame.Code)

			categoryID := remoteGame.CatId
			providerID := remoteGame.VenId
			channelID := remoteGame.ChanId

			// 从数据库查询对应的code
			categoryData, err := s.DAOManager.GameCategory.GetGameCategoryByID(ctx, categoryID)
			if err != nil {
				s.Errorf("[游戏同步] 获取分类信息失败: category ID: %d, err: %v", categoryID, err)
				mu.Lock()
				applyResult.Failed++
				mu.Unlock()
				return
			}
			categoryCode := categoryData.CategoryCode
			if categoryCode == "" {
				s.Errorf("[游戏同步] 分类编码为空: category ID: %d", categoryID)
				mu.Lock()
				applyResult.Failed++
				mu.Unlock()
				return
			}
			providerData, err := s.DAOManager.GameProvider.GetGameProviderByID(ctx, providerID)
			if err != nil {
				s.Errorf("[游戏同步] 获取厂商信息失败: provider ID: %d, err: %v", providerID, err)
				mu.Lock()
				applyResult.Failed++
				mu.Unlock()
				return
			}
			providerCode := providerData.ProviderCode
			if providerCode == "" {
				s.Errorf("[游戏同步] 厂商编码为空: provider ID: %d", providerID)
				mu.Lock()
				applyResult.Failed++
				mu.Unlock()
				return
			}
			channelCode := ""
			channelData, err := s.DAOManager.GameChannel.GetGameChannelByID(ctx, channelID)
			if err != nil {
				s.Errorf("[游戏同步] 获取渠道信息失败: channel ID: %d, err: %v", channelID, err)
			} else {
				channelCode = channelData.ChannelCode
			}
			if channelCode == "" {
				s.Errorf("[游戏同步] 渠道编码为空: channel ID: %d", channelID)
			} else {
				// 更新 channel 中的categoryList
				channelCategoryList := append(channelData.CategoryList, categoryCode)
				// 去重 categoryList
				channelCategoryList = utils.UniqueStringList(channelCategoryList)
				err = s.DAOManager.GameChannel.UpdateCategoryList(ctx, channelID, channelCategoryList)
				if err != nil {
					s.Errorf("[游戏同步] 更新渠道分类列表失败: channel ID: %d, err: %v", channelID, err)
					mu.Lock()
					applyResult.Failed++
					mu.Unlock()
					return
				}
			}

			gameCode := remoteGame.Code
			supportsEmbed := remoteGame.LoadType == 1
			supportsRedirect := remoteGame.LoadType == 2
			sourceData := map[string]interface{}{}
			jsonData, _ := json.Marshal(remoteGame)
			_ = json.Unmarshal(jsonData, &sourceData)
			sortNo := remoteGame.Id + 10000
			if GameRecordErr != nil || GameRecord == nil {
				s.Infof("[游戏新增] 即将创建: Code=%s, ChannelID=%d, CategoryID=%d, ProviderID=%d",
					gameCode, remoteGame.ChanId, remoteGame.CatId, remoteGame.VenId)

				mu.Lock()
				createList = append(createList, s.DAOManager.DB.Game.Create().
					SetCategoryCode(categoryCode).
					SetProviderCode(providerCode).
					SetChannelCode(channelCode).
					SetGameCode(gameCode).
					SetName(remoteGame.Name).
					SetImageURL(remoteGame.Image).
					SetProviderKey(remoteGame.VenKey).
					SetSortNo(sortNo).
					SetStatus(1).
					SetCreatedAt(time.Now()).
					SetUpdatedAt(time.Now()).
					SetSupportsEmbed(supportsEmbed).
					SetSource(sourceData).
					SetSupportsRedirect(supportsRedirect))
				mu.Unlock()

			} else {
				if s.compare(&platform_game.SyncDiff{}, remoteGame, GameRecord) || len(syncCols) > 0 {
					s.Infof("[游戏同步] 游戏 %s 需要更新", remoteGame.Code)
					update := s.DAOManager.DB.Game.
						UpdateOneID(GameRecord.ID).
						SetUpdatedAt(time.Now()).
						SetSource(sourceData)
					if len(syncCols) == 0 {
						syncCols = append(syncCols, "category_code")
						syncCols = append(syncCols, "provider_code")
						syncCols = append(syncCols, "channel_code")
						syncCols = append(syncCols, "provider_key")
					}
					for _, col := range syncCols {
						switch col {
						case "category_code":
							update.SetCategoryCode(categoryCode)
						case "provider_code":
							update.SetProviderCode(providerCode)
						case "channel_code":
							update.SetChannelCode(channelCode)
						case "game_code":
							update.SetGameCode(gameCode)
						case "name":
							update.SetName(remoteGame.Name)
						case "image_url":
							update.SetImageURL(remoteGame.Image)
						case "provider_key":
							update.SetProviderKey(remoteGame.VenKey)
						case "sort_no":
							update.SetSortNo(sortNo)
						case "status":
							update.SetStatus(1)
						case "supports_embed":
							update.SetSupportsEmbed(supportsEmbed)
						case "supports_redirect":
							update.SetSupportsRedirect(supportsRedirect)
						}
					}
					if _, err := update.Save(ctx); err != nil {
						s.Errorf("[游戏更新] 失败: %v", err)
						mu.Lock()
						applyResult.Failed++
						mu.Unlock()
						return
					}
					mu.Lock()
					applyResult.Updated++
					mu.Unlock()
				}

			}
		}(remoteGame, idx)
	}

	// 等待所有 goroutine 完成
	wg.Wait()
	if len(createList) > 0 {
		s.Infof("[游戏新增] 批量创建 %d 条游戏记录", len(createList))
		records, err := s.DAOManager.Game.BatchCreateGame(ctx, createList)
		if err != nil {
			s.Errorf("[游戏新增] 批量创建失败: %v", err)
			applyResult.Failed += int32(len(createList))
			return err
		}
		applyResult.Created += int32(len(records))
		s.Infof("[游戏新增] 批量创建成功, 共 %d 条", len(records))
	}
	return nil
}

// Run 执行游戏同步
func (s *GameSyncService) Run(ctx context.Context, client vendorgameservice.VendorGameService, syncCols []string, checkpointID int64) error {
	s.Infof("[游戏同步] ===== 开始执行同步 =====")

	// 先执行预检查
	s.Infof("[游戏同步] 执行预检查")
	previewResp, remoteResp, err := s.Preview(ctx, client, nil)
	if err != nil {
		s.Errorf("[游戏同步] 预检查失败: %v", err)
		return err
	}
	// 创建并启动进度队列
	s.Infof("[游戏同步] 启动进度队列")
	s.progressQueue.Start(ctx)
	defer s.progressQueue.Stop()
	if previewResp.Stats.UpdateTotal == 0 && previewResp.Stats.CreateTotal == 0 && previewResp.Stats.DeleteTotal == 0 && previewResp.Stats.RemoteTotal == previewResp.Stats.LocalTotal && len(syncCols) == 0 {
		s.Infof("[游戏同步] 无需更新，直接返回")
		s.Infof("[游戏同步] UpdateTotal=%d, CreateTotal=%d, DeleteTotal=%d, RemoteTotal=%d, LocalTotal=%d",
			previewResp.Stats.UpdateTotal, previewResp.Stats.CreateTotal, previewResp.Stats.DeleteTotal, previewResp.Stats.RemoteTotal, previewResp.Stats.LocalTotal)
		// 更新checkpointID进度为100
		s.progressQueue.Send(&ProgressMessage{
			TableName:      "game",
			ProcessedCount: previewResp.Stats.RemoteTotal,
			RemoteTotal:    previewResp.Stats.RemoteTotal,
			LocalTotal:     previewResp.Stats.LocalTotal,
			Progress:       100,
			CheckpointID:   checkpointID,
		})
		return nil
	}
	if err := s.validateRequiredTables(ctx); err != nil {
		s.Errorf("[游戏同步] 依赖表校验失败: %v", err)
		return err
	}
	// 把remoteResp.Data拆分为多条一批进行处理（可根据实际情况调整批次大小）
	batchSize := s.config.SyncBatchSize
	s.Infof("[游戏同步] 预检查完成: remote_total=%d, local_total=%d, 检查点已创建: checkpointID=%d, batch_size=%d",
		previewResp.Stats.RemoteTotal, previewResp.Stats.LocalTotal, checkpointID, batchSize)
	totalCount := len(remoteResp.Data)
	apply := &Apply{}
	for i := 0; i < len(remoteResp.Data); i += batchSize {
		end := i + batchSize
		if end > len(remoteResp.Data) {
			end = len(remoteResp.Data)
		}
		batch := remoteResp.Data[i:end]
		s.Infof("[游戏同步] 处理批次: start=%d, end=%d", i, end)
		err = s.processGameDataWithProgress(ctx, batch, apply, syncCols, checkpointID)
		if err != nil {
			s.Errorf("[游戏同步] 处理游戏数据失败: %v", err)
			return err
		}
		progress := CalculateProgress(int64(i+1), int64(totalCount))
		msg := &ProgressMessage{
			TableName:      "game",
			ProcessedCount: int32(i + 1),
			RemoteTotal:    previewResp.Stats.RemoteTotal,
			LocalTotal:     previewResp.Stats.LocalTotal,
			Progress:       progress,
			CheckpointID:   checkpointID,
			Created:        apply.Created,
			Updated:        apply.Updated,
			Deleted:        apply.Deleted,
			Failed:         apply.Failed,
			Skipped:        apply.Skipped,
		}
		s.Infof("[游戏同步] 发送进度消息: 表=game, 处理数=%d, 总数=%d, 进度=%d%%", i+1, totalCount, progress)
		s.progressQueue.Send(msg)
	}
	if err != nil {
		s.Errorf("[游戏同步] 处理游戏数据失败: %v", err)
		return err
	}

	// 执行逆向同步
	s.Infof("[游戏同步] 开始执行逆向同步")
	err = s.ReverseSync(ctx, client, remoteResp, apply)
	if err != nil {
		s.Errorf("❌ [游戏同步] 逆向同步失败: %v", err)
		return err
	}
	s.Infof("[游戏同步] 逆向同步完成: deleted=%d", apply.Deleted)

	// 最后一次进度更新（100%）
	s.Infof("[游戏同步] 发送最终进度消息（100%%）")
	finalMsg := &ProgressMessage{
		TableName:      "game",
		ProcessedCount: previewResp.Stats.RemoteTotal,
		RemoteTotal:    previewResp.Stats.RemoteTotal,
		LocalTotal:     previewResp.Stats.LocalTotal,
		Progress:       100,
		CheckpointID:   checkpointID,
		Created:        apply.Created,
		Updated:        apply.Updated,
		Deleted:        apply.Deleted,
		Failed:         apply.Failed,
		Skipped:        apply.Skipped,
	}
	s.progressQueue.Send(finalMsg)
	s.Infof("[游戏同步] ===== 同步完成 =====")
	// 构建执行结果
	return nil
}

// fetchLocal 获取本地所有游戏
func (s *GameSyncService) fetchLocal(ctx context.Context) ([]*ent.Game, map[string]*ent.Game, error) {
	games, err := s.DAOManager.Game.GetAllGames(ctx)
	if err != nil {
		return nil, nil, err
	}

	// 构建本地游戏索引（使用SourceGameCode作为键）
	index := make(map[string]*ent.Game)
	for _, game := range games {
		index[game.GameCode] = game
	}

	return games, index, nil
}

// DependencyIndex 依赖索引结构
type DependencyIndex struct {
	// 远程ID -> 本地ID的映射
	Categories map[int64]int64
	Providers  map[int64]int64
	Channels   map[int64]int64
}

// 比较游戏的本地和远程数据
func (s *GameSyncService) compareAll(remote *vendorgameservice.GameInfo, localIndex map[string]*ent.Game, depIndex *DependencyIndex) *platform_game.SyncDiff {
	local, exists := localIndex[remote.Code]

	// 初始化差异记录
	diff := &platform_game.SyncDiff{
		ObjectType: "game",
		ObjectId:   remote.Id,
		ObjectCode: remote.Code,
		RemoteId:   remote.Id,
		RemoteCode: remote.Code,
	}

	// 如果本地不存在该游戏
	if !exists {
		diff.Action = "create"
		diff.Reason = "本地不存在该游戏"
		return diff
	}

	s.compare(diff, remote, local)
	return diff
}

func (s *GameSyncService) compare(diff *platform_game.SyncDiff, remote *vendorgameservice.GameInfo, local *ent.Game) bool {
	if !utils.ObjectEqual(local.Source, remote) {
		diff.Action = constant.SyncActionUpdate
		diff.Reason = fmt.Sprintf("游戏变更")
		diff.ConflictType = "source_changed"
		s.Infof("[游戏同步] 检测到游戏设置变更")
		return true
	}
	diff.Action = constant.SyncActionNoop
	diff.Reason = "本地和远程数据一致"
	return false
}

// 逆向同步：检查本地数据在远程是否存在，不存在则软删除
func (s *GameSyncService) ReverseSync(ctx context.Context, client vendorgameservice.VendorGameService, remoteResp *RemoteGameResponse, apply *Apply) error {
	// 构建远程游戏编码索引
	remoteIndex := make(map[string]bool)
	for _, remoteGame := range remoteResp.Data {
		remoteIndex[remoteGame.Code] = true
	}

	// 获取本地游戏数据
	localGames, err := s.DAOManager.Game.GetAllGames(ctx)
	if err != nil {
		s.Errorf("[游戏逆向同步] ✗ 获取本地数据失败: %v\n", err)
		return err
	}
	s.Infof("[游戏逆向同步] ✓ 获取本地数据成功, 共 %d 条\n", len(localGames))

	// 使用信号量控制并发数为10
	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup
	var mu sync.Mutex // 保护 apply 的访问

	for idx, localGame := range localGames {
		wg.Add(1)
		go func(localGame *ent.Game, index int) {
			defer wg.Done()

			// 获取信号量
			sem <- struct{}{}
			defer func() { <-sem }()

			// 如果本地游戏在远程不存在，则软删除
			if !remoteIndex[localGame.GameCode] {
				_, err := s.DAOManager.Game.UpdateGame(ctx, localGame.ID, map[string]interface{}{
					"deleted_at": time.Now(),
				})

				if err != nil {
					s.Errorf("[游戏逆向同步] 软删除失败: %v", err)
					mu.Lock()
					apply.Failed++
					mu.Unlock()
					return
				}
				mu.Lock()
				apply.Deleted++
				mu.Unlock()
				s.Infof("[游戏逆向同步] ✓ 已软删除游戏: %s (ID: %d)", localGame.GameCode, localGame.ID)
			}
		}(localGame, idx)
	}

	// 等待所有 goroutine 完成
	wg.Wait()

	s.Infof("[游戏逆向同步] ✓ 完成，删除: %d", apply.Deleted)
	return nil
}

func (s *GameSyncService) getRemoteGame(ctx context.Context, client vendorgameservice.VendorGameService) (*RemoteGameResponse, error) {
	s.Infof("[同步数据源] 使用远程客户端获取游戏信息")
	remoteResp, err := client.GetGame(ctx, &vendorgameservice.GetGameRequest{})
	if err != nil {
		s.Errorf("❌ [同步数据源] 获取远程数据失败: %v", err)
		return nil, err
	}
	s.Infof("[同步数据源] 获取到远程数据: count=%d", len(remoteResp.GameList))
	return &RemoteGameResponse{Data: remoteResp.GameList}, nil
}

type RemoteGameResponse struct {
	Data []*vendorgameservice.GameInfo `json:"data"`
}
