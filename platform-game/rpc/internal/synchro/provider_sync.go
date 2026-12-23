package game_sync

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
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

// ===== 提供商同步服务 =====

// ProviderSyncService 提供商同步服务
type ProviderSyncService struct {
	DAOManager    *dao.Manager
	config        config.Config
	progressQueue *ProgressQueue
	logx.Logger
}

// NewProviderSyncService 创建提供商同步服务
func NewProviderSyncService(ctx context.Context, config config.Config, daoManager *dao.Manager) *ProviderSyncService {
	return &ProviderSyncService{
		DAOManager:    daoManager,
		config:        config,
		progressQueue: NewProgressQueue(daoManager),
		Logger:        logx.WithContext(ctx),
	}
}

// Preview 预检查提供商同步
func (s *ProviderSyncService) Preview(ctx context.Context, client vendorgameservice.VendorGameService, req *platform_game.SyncPreviewRequest) (*platform_game.SyncPreviewResp, *RemoteProviderResponse, error) {
	// 获取远程提供商数据
	remoteResp, err := s.getRemoteGameProviders(ctx, client)
	if err != nil {
		s.Errorf("[提供商预检查] 获取测试数据失败: %v", err)
		return nil, nil, err
	}
	remote := remoteResp.Data

	// 获取本地提供商数据
	local, localIndex, err := s.fetchLocal(ctx)
	if err != nil {
		return nil, nil, err
	}

	// 转换为接口切片
	remoteItems := make([]interface{}, len(remote))
	for i, v := range remote {
		remoteItems[i] = v
	}

	// 转换本地索引为接口类型
	localIndexInterface := make(map[string]interface{})
	for k, v := range localIndex {
		localIndexInterface[k] = v
	}

	// 当 req 为 nil 时，返回全量结果不做分页
	if req == nil {
		handler := &SyncPageHandler{
			RemoteData: remoteItems,
			LocalIndex: localIndexInterface,
			CompareFunc: func(item interface{}, localIndex map[string]interface{}) *platform_game.SyncDiff {
				remoteProvider := item.(*vendorgameservice.VendorInfo)
				localIdx := make(map[string]*ent.GameProvider)
				for k, v := range localIndex {
					localIdx[k] = v.(*ent.GameProvider)
				}
				return s.compareAll(remoteProvider, localIdx)
			},
			PageSize: 0,
			Page:     0,
			SkipNoop: false,
		}
		result := handler.Handle(int64(len(remote)), int64(len(local)))
		return result, remoteResp, nil
	}

	// 创建分页处理器
	handler := &SyncPageHandler{
		RemoteData: remoteItems,
		LocalIndex: localIndexInterface,
		CompareFunc: func(item interface{}, localIndex map[string]interface{}) *platform_game.SyncDiff {
			remoteProvider := item.(*vendorgameservice.VendorInfo)
			localIdx := make(map[string]*ent.GameProvider)
			for k, v := range localIndex {
				localIdx[k] = v.(*ent.GameProvider)
			}
			return s.compareAll(remoteProvider, localIdx)
		},
		PageSize: req.PageSize,
		Page:     req.Page,
		SkipNoop: req.IsSkip,
	}

	// 处理分页逻辑
	result := handler.Handle(int64(len(remote)), int64(len(local)))

	return result, remoteResp, nil
}

// 处理提供商数据的创建和更新（从 Run 提取的业务逻辑）
func (s *ProviderSyncService) processProviderDataWithProgress(ctx context.Context, remoteData []*vendorgameservice.VendorInfo, applyResult *Apply, syncCols []string, checkpointID int64) error {
	i := 0
	counterMap := make(map[string]int) // 用于记录每个 source_provider_code 的计数，确保唯一性
	nameMap := make(map[string]string)
	createList := make([]*ent.GameProviderCreate, 0, len(remoteData))
	for _, remoteProvider := range remoteData {
		if counterMap[remoteProvider.Code] > 0 {
			s.Errorf("[提供商同步] 检测到重复的远程提供商编码: %s, 计数器: %d, 跳过处理", remoteProvider.Code, counterMap[remoteProvider.Code])
			applyResult.Failed++
			continue
		}
		nameMap[remoteProvider.Code] = remoteProvider.Name
		// 更新计数器
		counterMap[remoteProvider.Code]++
		i++
		// 检查本地是否存在该提供商（使用上游提供商编码）
		localProvider, err := s.DAOManager.GameProvider.GetGameProviderByCode(ctx, remoteProvider.Code)
		// 生成 P9 内部的提供商编码
		providerCode := remoteProvider.Code
		status := int64(remoteProvider.Status)
		if status == 0 {
			// 如果状态为 0，则默认设置为 2（禁用状态）
			status = constant.CloseStatus
		}
		sourceData := map[string]interface{}{}
		jsonData, _ := json.Marshal(remoteProvider)
		_ = json.Unmarshal(jsonData, &sourceData)
		var sortNo int64
		if remoteProvider.Weight <= 0 {
			sortNo = remoteProvider.Id + 10000
		} else {
			sortNo = remoteProvider.Weight + 10000
		}
		if err != nil || localProvider == nil {
			// 根据 ChanId 查询对应的 channel_code
			channelCode := ""
			if remoteProvider.ChanId > 0 {
				ch, err := s.DAOManager.GameChannel.GetGameChannelByID(ctx, remoteProvider.ChanId)
				if err == nil && ch != nil {
					channelCode = ch.ChannelCode
					s.Debugf("[提供商同步] 获取 channel_code 成功: chanId=%d, channelCode=%s", remoteProvider.ChanId, channelCode)
				} else if remoteProvider.ChanId > 0 {
					s.Errorf("[提供商同步] 根据 ChanId 获取 channel_code 失败: chanId=%d, 错误=%v", remoteProvider.ChanId, err)
				}
			}
			createBuilder := s.DAOManager.DB.GameProvider.Create().
				SetID(remoteProvider.Id).
				SetProviderCode(providerCode).
				SetName(remoteProvider.Name).
				SetAbbreviation(remoteProvider.Abbr).
				SetSortNo(sortNo).
				SetStatus(status).
				SetSource(sourceData).
				SetSettings(convertSettingsToGameProviderSettings(remoteProvider.Settings)).
				SetDescription(remoteProvider.Notes).
				SetCreatedAt(time.Now()).
				SetUpdatedAt(time.Now())
			if channelCode != "" {
				createBuilder.SetChannelCode(channelCode)
			}
			createList = append(createList, createBuilder)
		} else {
			s.Infof("[提供商同步] 检测到需要更新的提供商: %s", remoteProvider.Code)
			update := s.DAOManager.DB.GameProvider.
				UpdateOneID(localProvider.ID).
				SetUpdatedAt(time.Now()).
				SetSource(sourceData)

			if len(syncCols) == 0 {
				syncCols = append(syncCols, "name")
				syncCols = append(syncCols, "channel_code")
				syncCols = append(syncCols, "abbreviation")
				syncCols = append(syncCols, "settings")
				syncCols = append(syncCols, "description")
			}
			for _, col := range syncCols {
				switch col {
				case "name":
					update.SetName(remoteProvider.Name)
				case "status":
					update.SetStatus(status)
				case "sort_no":
					update.SetSortNo(sortNo)
				case "channel_code":
					// 根据 ChanId 查询对应的 channel_code
					if remoteProvider.ChanId > 0 {
						ch, err := s.DAOManager.GameChannel.GetGameChannelByID(ctx, remoteProvider.ChanId)
						if err == nil && ch != nil {
							update.SetChannelCode(ch.ChannelCode)
							s.Debugf("[提供商更新] 获取 channel_code 成功: chanId=%d, channelCode=%s", remoteProvider.ChanId, ch.ChannelCode)
						} else {
							update.ClearChannelCode()
							s.Errorf("[提供商更新] 根据 ChanId 获取 channel_code 失败: chanId=%d, 错误=%v", remoteProvider.ChanId, err)
						}
					} else {
						update.ClearChannelCode()
					}
				case "abbreviation":
					update.SetAbbreviation(remoteProvider.Abbr)
				case "settings":
					update.SetSettings(convertSettingsToGameProviderSettings(remoteProvider.Settings))
				case "description":
					update.SetDescription(remoteProvider.Notes)
				}
			}

			if _, err := update.Save(ctx); err != nil {
				s.Errorf("[提供商更新] 失败: %v", err)
				applyResult.Failed++
				continue
			}
			applyResult.Updated++
			s.Infof("[提供商更新] ✓ 已更新提供商: %s", remoteProvider.Code)
		}
	}
	if len(createList) > 0 {
		_, err := s.DAOManager.GameProvider.BatchCreateGameProvider(ctx, createList)
		if err != nil {
			s.Errorf("[提供商新增] 批量创建失败: %v", err)
			applyResult.Failed += int32(len(createList))
		} else {
			applyResult.Created += int32(len(createList))
		}
	}
	return nil
}

func (s *ProviderSyncService) Run(ctx context.Context, client vendorgameservice.VendorGameService, syncCols []string, checkpointID int64) error {
	s.Infof("[提供商同步] ===== 开始执行同步 =====")

	// 先执行预检查
	s.Infof("[提供商同步] 执行预检查")
	previewResp, remoteResp, err := s.Preview(ctx, client, nil)
	if err != nil {
		s.Errorf("[提供商同步] 预检查失败: %v", err)
		return err
	}
	// 创建并启动进度队列
	s.progressQueue.Start(ctx)
	defer s.progressQueue.Stop()
	batchSize := s.config.SyncBatchSize
	s.Infof("[提供商同步] 预检查完成: remote_total=%d, local_total=%d, 检查点已创建: checkpointID=%d, batch_size=%d",
		previewResp.Stats.RemoteTotal, previewResp.Stats.LocalTotal, checkpointID, batchSize)
	totalCount := len(remoteResp.Data)
	apply := &Apply{}
	for i := 0; i < len(remoteResp.Data); i += batchSize {
		end := i + batchSize
		if end > len(remoteResp.Data) {
			end = len(remoteResp.Data)
		}
		batch := remoteResp.Data[i:end]
		s.Infof("[提供商同步] 处理批次: start=%d, end=%d", i, end)
		err = s.processProviderDataWithProgress(ctx, batch, apply, syncCols, checkpointID)
		if err != nil {
			s.Errorf("[提供商同步] 处理数据失败: %v", err)
			return err
		}
		progress := CalculateProgress(int64(i+1), int64(totalCount))
		msg := &ProgressMessage{
			TableName:      "provider",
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
		s.Infof("[提供商同步] 发送进度消息: 表=provider, 处理数=%d, 总数=%d, 进度=%d%%", i+1, totalCount, progress)
		s.progressQueue.Send(msg)
	}
	if err != nil {
		s.Errorf("[提供商同步] 处理提供商数据失败: %v", err)
		return err
	}

	// 执行逆向同步
	s.Infof("[提供商同步] 开始执行逆向同步")
	err = s.ReverseSync(ctx, client, remoteResp, apply)
	if err != nil {
		s.Errorf("❌ [提供商同步] 逆向同步失败: %v", err)
		return err
	}
	s.Infof("[提供商同步] 逆向同步完成: deleted=%d", apply.Deleted)

	// 最后一次进度更新（100%）
	s.Infof("[提供商同步] 发送最终进度消息（100%%）")
	finalMsg := &ProgressMessage{
		TableName:      "provider",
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

	s.Infof("[提供商同步] ===== 同步完成 =====")
	// 构建执行结果
	return nil
}

// fetchLocal 获取本地所有提供商
func (s *ProviderSyncService) fetchLocal(ctx context.Context) ([]*ent.GameProvider, map[string]*ent.GameProvider, error) {
	providers, err := s.DAOManager.GameProvider.GetAllGameProviders(ctx)
	if err != nil {
		return nil, nil, err
	}

	// 构建本地提供商索引（按上游提供商编码）
	index := make(map[string]*ent.GameProvider)
	for _, provider := range providers {
		if provider.ProviderCode != "" {
			index[provider.ProviderCode] = provider
		}
	}

	return providers, index, nil
}

// 比较单个提供商的本地和远程数据
func (s *ProviderSyncService) compareAll(remote *vendorgameservice.VendorInfo, localIndex map[string]*ent.GameProvider) *platform_game.SyncDiff {
	local, exists := localIndex[remote.Code]

	// 初始化差异记录
	diff := &platform_game.SyncDiff{
		ObjectType: "provider",
		ObjectId:   remote.Id,
		ObjectCode: remote.Code,
		RemoteId:   remote.Id,
		RemoteCode: remote.Code,
	}

	// 如果本地不存在该提供商
	if !exists {
		diff.Action = "create"
		diff.Reason = "本地不存在该提供商"
		return diff
	}

	s.compare(diff, remote, local)
	return diff
}

func (s *ProviderSyncService) compare(diff *platform_game.SyncDiff, remote *vendorgameservice.VendorInfo, local *ent.GameProvider) bool {
	// 使用ObjectEqual进行对象比较，忽略字段顺序
	if !utils.ObjectEqual(local.Source, remote) {
		diff.Action = constant.SyncActionUpdate
		diff.Reason = fmt.Sprintf("提供商变更: %s -> %s", utils.JSON(local.Source), utils.JSON(remote))
		diff.ConflictType = "source_changed"
		s.Infof("[提供商同步] 检测到提供商变更")
		return true
	}
	diff.Action = constant.SyncActionNoop
	diff.Reason = "本地和远程数据一致"
	return false
}

// 逆向同步：检查本地数据在远程是否存在，不存在则软删除
func (s *ProviderSyncService) ReverseSync(ctx context.Context, client vendorgameservice.VendorGameService, remoteResp *RemoteProviderResponse, apply *Apply) error {
	s.Infof("[提供商逆向同步] 开始执行逆向同步")

	// 构建远程提供商编码索引
	remoteIndex := make(map[string]bool)
	for _, remoteProvider := range remoteResp.Data {
		remoteIndex[remoteProvider.Code] = true
	}

	// 获取本地提供商数据
	localProviders, err := s.DAOManager.GameProvider.GetAllGameProviders(ctx)
	if err != nil {
		s.Errorf("[提供商逆向同步] ✗ 获取本地数据失败: %v", err)
		return err
	}
	s.Infof("[提供商逆向同步] ✓ 获取本地数据成功, 共 %d 条", len(localProviders))

	// 在事务中执行软删除
	tx, err := s.DAOManager.DB.Tx(ctx)
	if err != nil {
		return fmt.Errorf("starting transaction: %w", err)
	}

	_ = func(tx *ent.Tx, err error) error {
		if rerr := tx.Rollback(); rerr != nil {
			err = fmt.Errorf("%w: rolling back transaction: %v", err, rerr)
		}
		return err
	}

	for _, localProvider := range localProviders {
		// 如果本地提供商在远程不存在，则软删除
		if !remoteIndex[localProvider.ProviderCode] {
			err := tx.GameProvider.UpdateOne(localProvider).
				SetDeletedAt(time.Now()).
				Exec(ctx)

			if err != nil {
				s.Errorf("[提供商逆向同步] 软删除失败: %v", err)
				apply.Failed++
				continue
			}
			apply.Deleted++
			s.Infof("[提供商逆向同步] ✓ 已软删除提供商: %s (ID: %d)", localProvider.ProviderCode, localProvider.ID)
		}
	}

	err = tx.Commit()

	if err != nil {
		return err
	}

	s.Infof("[提供商逆向同步] ✓ 完成，删除: %d", apply.Deleted)
	return nil
}

func (s *ProviderSyncService) getRemoteGameProviders(ctx context.Context, client vendorgameservice.VendorGameService) (*RemoteProviderResponse, error) {
	s.Infof("[同步数据源] 使用远程客户端获取数据")
	remoteResp, err := client.GetVendor(ctx, &vendorgameservice.Empty{})
	if err != nil {
		s.Errorf("❌ [同步数据源] 获取远程数据失败: %v", err)
		return nil, err
	}
	s.Infof("[同步数据源] ✓ 获取远程数据成功, 共 %d 条", len(remoteResp.VendorList))
	return &RemoteProviderResponse{Data: remoteResp.VendorList}, nil
}

type RemoteProviderResponse struct {
	Data []*vendorgameservice.VendorInfo `json:"data"`
}

// convertSettingsToGameProviderSettings 将远程服务的 Settings (map[string]string) 转换为 GameProviderSettings
// 支持两种格式：
// 1. JSON 数组格式："[\"US\", \"CN\", \"SG\", \"IL\"]"
// 2. 逗号分隔格式："US,CN,SG,IL"
func convertSettingsToGameProviderSettings(settings map[string]string) *platform_game.GameProviderSettings {
	if settings == nil || len(settings) == 0 {
		return nil
	}

	result := &platform_game.GameProviderSettings{}

	// 处理 blocked_countries
	if blockedStr, exists := settings["blocked_countries"]; exists && blockedStr != "" {
		result.BlockedCountries = parseCountriesList(blockedStr)
	}

	// 处理 allowed_countries
	if allowedStr, exists := settings["allowed_countries"]; exists && allowedStr != "" {
		result.AllowedCountries = parseCountriesList(allowedStr)
	}

	return result
}

// parseCountriesList 解析国家列表，支持 JSON 数组格式和逗号分隔格式
func parseCountriesList(input string) []string {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil
	}

	// 尝试作为 JSON 数组解析
	if strings.HasPrefix(input, "[") && strings.HasSuffix(input, "]") {
		var countries []string
		if err := json.Unmarshal([]byte(input), &countries); err == nil {
			return countries
		}
	}

	// 作为逗号分隔的字符串解析
	parts := strings.Split(input, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
