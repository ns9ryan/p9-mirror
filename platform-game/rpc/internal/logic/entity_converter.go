package logic

import (
	"context"
	"sort"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/dao"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/internal/utils"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
	platformgame "oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

func GameCategoryModelToProto(category *ent.GameCategory) *platformgame.GameCategoryInfo {
	return &platformgame.GameCategoryInfo{
		Id:           category.ID,
		CategoryCode: category.CategoryCode,
		Name:         category.Name,
		SortNo:       int32(category.SortNo),
		Status:       int32(category.Status),
		NameI18N:     category.NameI18n,
		IsDeleted:    IsDel(category.DeletedAt),
		CreatedAt:    category.CreatedAt.Unix(),
		UpdatedAt:    category.UpdatedAt.Unix(),
		UserCode:     category.UserCode,
		UserName:     category.UserName,
	}
}

func GameCategoryModelToProtoList(categories []*ent.GameCategory) []*platformgame.GameCategoryInfo {
	categoriesProto := make([]*platformgame.GameCategoryInfo, 0, len(categories))
	for _, category := range categories {
		if category == nil {
			continue
		}
		categoriesProto = append(categoriesProto, GameCategoryModelToProto(category))
	}
	return categoriesProto
}

func ChannelModelToProto(ctx context.Context, channelDAO *dao.GameChannelDAO, categoryDAO *dao.GameCategoryDAO, channel *ent.GameChannel) *platformgame.GameChannelInfo {
	// 根据channel.CategoryList查询category表中对应source字段，生成CategoryCodeInfoList
	categoryCodeInfoList := categoryDAO.GetCategoryCodeInfoList(ctx, channel.CategoryList)

	// 获取分类code集合、游戏厂商数量、游戏数量
	providerCount, gameCount, _ := channelDAO.GetProviderCountAndGameCountByChannelCode(ctx, channel.ChannelCode)

	return &platformgame.GameChannelInfo{
		Id:                   channel.ID,
		ChannelCode:          channel.ChannelCode,
		Name:                 channel.Name,
		CategoryCodeInfoList: categoryCodeInfoList,
		LoadType:             int32(channel.LoadType),
		ProviderCount:        int32(providerCount),
		GameCount:            int32(gameCount),
		SortNo:               int32(channel.SortNo),
		Status:               int32(channel.Status),
		IsDeleted:            IsDel(channel.DeletedAt),
		CreatedAt:            channel.CreatedAt.Unix(),
		UpdatedAt:            channel.UpdatedAt.Unix(),
		UserCode:             channel.UserCode,
		UserName:             channel.UserName,
	}
}

func ChannelModelToProtoList(ctx context.Context, channelDAO *dao.GameChannelDAO, categoryDAO *dao.GameCategoryDAO, channels []*ent.GameChannel) []*platformgame.GameChannelInfo {
	channelsProto := make([]*platformgame.GameChannelInfo, 0, len(channels))
	for _, channel := range channels {
		if channel == nil {
			continue
		}
		channelsProto = append(channelsProto, ChannelModelToProto(ctx, channelDAO, categoryDAO, channel))
	}
	return channelsProto
}

func ProviderModelToProto(provider *ent.GameProvider, channelName string) *platformgame.ProviderInfo {
	// 转换settings
	var settings *platformgame.GameProviderSettings
	if provider.Settings != nil {
		settings = &platformgame.GameProviderSettings{
			AllowedCountries: provider.Settings.AllowedCountries,
			BlockedCountries: provider.Settings.BlockedCountries,
		}
	}

	return &platformgame.ProviderInfo{
		Id:           provider.ID,
		ProviderCode: provider.ProviderCode,
		ChannelCode:  provider.ChannelCode,
		ProviderName: provider.Name,
		ChannelName:  channelName,
		Abbreviation: provider.Abbreviation,
		LogoUrl:      provider.LogoURL,
		SortNo:       int32(provider.SortNo),
		Status:       int32(provider.Status),
		IsDeleted:    IsDel(provider.DeletedAt),
		CreatedAt:    provider.CreatedAt.Unix(),
		UpdatedAt:    provider.UpdatedAt.Unix(),
		Settings:     settings,
		UserCode:     provider.UserCode,
		UserName:     provider.UserName,
	}
}

type GameInfoExt struct {
	CategoryCodeInfo *platform_game.GameCategoryCodeInfo
	ProviderName     string
	ChannelName      string
	TagList          []*platform_game.GameTag
}

func GameModelToProto(gameRecord *ent.Game, ext *GameInfoExt) *platformgame.GameInfo {
	return &platformgame.GameInfo{
		Id:               gameRecord.ID,
		GameCode:         gameRecord.GameCode,
		Name:             gameRecord.Name,
		Status:           int32(gameRecord.Status),
		CategoryCode:     gameRecord.CategoryCode,
		ProviderCode:     gameRecord.ProviderCode,
		ChannelCode:      gameRecord.ChannelCode,
		CategoryCodeInfo: ext.CategoryCodeInfo,
		ProviderName:     ext.ProviderName,
		ChannelName:      ext.ChannelName,
		CurrencyCodeList: gameRecord.CurrencyList,
		ProviderKey:      gameRecord.ProviderKey,
		ImageUrl:         gameRecord.ImageURL,
		SortNo:           gameRecord.SortNo,
		SupportsEmbed:    gameRecord.SupportsEmbed,
		SupportsRedirect: gameRecord.SupportsRedirect,
		TagList:          ext.TagList,
		IsDeleted:        IsDel(gameRecord.DeletedAt),
		CreatedAt:        gameRecord.CreatedAt.Unix(),
		UpdatedAt:        gameRecord.UpdatedAt.Unix(),
		UserCode:         gameRecord.UserCode,
		UserName:         gameRecord.UserName,
	}
}

func CheckpointModelToProto(checkpoint *ent.GameSyncCheckpoint) *platformgame.GameSyncCheckpointInfo {
	return &platformgame.GameSyncCheckpointInfo{
		Id:              checkpoint.ID,
		SyncScope:       checkpoint.SyncScope,
		CheckpointValue: checkpoint.CheckpointValue,
		RemoteTotal:     checkpoint.RemoteTotal,
		LocalTotal:      checkpoint.LocalTotal,
		CreatedCount:    checkpoint.CreatedCount,
		UpdatedCount:    checkpoint.UpdatedCount,
		DeletedCount:    checkpoint.DeletedCount,
		FailedCount:     checkpoint.FailedCount,
		Progress:        int32(checkpoint.Progress),
		SyncStatus:      int32(checkpoint.SyncStatus),
		LastSyncAt:      checkpoint.LastSyncAt.Unix(),
		LastSuccessAt:   checkpoint.LastSuccessAt.Unix(),
		LastError:       checkpoint.LastErrorMessage,
		CreatedAt:       checkpoint.CreatedAt.Unix(),
		UpdatedAt:       checkpoint.UpdatedAt.Unix(),
	}
}

func CheckpointModelToProtoList(checkpoints []*ent.GameSyncCheckpoint) []*platformgame.GameSyncCheckpointInfo {
	checkpointsProto := make([]*platformgame.GameSyncCheckpointInfo, 0, len(checkpoints))
	for _, checkpoint := range checkpoints {
		if checkpoint == nil {
			continue
		}
		checkpointsProto = append(checkpointsProto, CheckpointModelToProto(checkpoint))
	}
	return checkpointsProto
}

// IsDel 检查是否已被软删除（DeletedAt 不为零值）
// 返回 1 表示已删除，0 表示未删除
func IsDel(deletedAt time.Time) int32 {
	if !deletedAt.IsZero() {
		return 1
	}
	return 0
}

// GameTagModelToProto 将游戏标签模型转换为 proto（从 game_tag_relation 表聚合游戏数量）
func GameTagModelToProtoList(svcCtx *svc.ServiceContext, ctx context.Context, tags []*ent.GameTag) []*platformgame.GameTagInfo {
	// 批量查询关联关系
	tagIDs := make([]int64, 0, len(tags))
	for _, tag := range tags {
		if tag != nil {
			tagIDs = append(tagIDs, tag.ID)
		}
	}
	gameCountMap := make(map[int64]int)
	if len(tagIDs) > 0 {
		var err error
		gameCountMap, err = svcCtx.DAOManager.GameTag.CountGamesByTagIDs(ctx, tagIDs)
		if err != nil {
			// 这里不返回 RPC 响应，而是记录错误并继续
			logx.Errorf("[GameTagModelToProtoList] build game relations failed: %v", err)
		}
	}

	tagsProto := make([]*platformgame.GameTagInfo, 0, len(tags))
	for _, tag := range tags {
		if tag == nil {
			continue
		}
		tagsProto = append(tagsProto, &platformgame.GameTagInfo{
			Id:            tag.ID,
			Name:          tag.Name,
			NameI18N:      utils.JSON(tag.NameI18n),
			MatchKeywords: tag.MatchKeywords,
			SortNo:        int64(tag.SortNo),
			Status:        int64(tag.Status),
			GameCount:     int64(gameCountMap[tag.ID]),
			Source:        utils.JSON(tag.Source),
			DeletedAt:     IsDel(tag.DeletedAt),
			UserCode:      tag.UserCode,
			UserName:      tag.UserName,
			CreatedAt:     int64(tag.CreatedAt.Unix()),
			UpdatedAt:     int64(tag.UpdatedAt.Unix()),
		})
	}
	return tagsProto
}

// GameHomepageLayoutModelToProto 将 GameHomepageLayout 模型转换为 proto
func GameHomepageLayoutModelToProto(layout *ent.GameHomepageLayout) *platformgame.GameHomepageLayoutInfo {
	sections := []*platformgame.Section{}
	for _, s := range layout.Sections {
		sections = append(sections, &s)
	}
	// 按 Sort 字段升序排序
	sort.Slice(sections, func(i, j int) bool {
		return sections[i].SortNo < sections[j].SortNo
	})
	return &platformgame.GameHomepageLayoutInfo{
		Id:        layout.ID,
		Code:      layout.Code,
		Status:    int32(layout.Status),
		Sections:  sections,
		UserCode:  layout.UserCode,
		UserName:  layout.UserName,
		CreatedAt: layout.CreatedAt.Unix(),
		UpdatedAt: layout.UpdatedAt.Unix(),
	}
}

// GameHomepageLayoutModelToProtoList 将 GameHomepageLayout 模型列表转换为 proto 列表
func GameHomepageLayoutModelToProtoList(layouts []*ent.GameHomepageLayout) []*platformgame.GameHomepageLayoutInfo {
	layoutsProto := make([]*platformgame.GameHomepageLayoutInfo, 0, len(layouts))
	for _, layout := range layouts {
		if layout == nil {
			continue
		}
		layoutsProto = append(layoutsProto, GameHomepageLayoutModelToProto(layout))
	}
	return layoutsProto
}
