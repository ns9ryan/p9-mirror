package logic

import (
	"encoding/json"
	"fmt"
	"strings"

	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/platform-game/api/internal/constant"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	"oa.98ent.com/p9/platform-game/api/internal/utils"
	platformgame "oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

func CategoryProtoToResponse(ctx context.Context, category *platformgame.GameCategoryInfo) *types.GameCategoryResp {
	lang := i18n.Lang(ctx, nil)
	name := category.Name
	if val, ok := category.NameI18N[lang]; ok && val != "" {
		name = val
	}
	return &types.GameCategoryResp{
		ID:           category.Id,
		CategoryCode: category.CategoryCode,
		Name:         name,
		SortNo:       int32(category.SortNo),
		Status:       int16(category.Status),
		UpdatedAt:    category.UpdatedAt,
		CreatedAt:    category.CreatedAt,
		IsDeleted:    int16(category.IsDeleted),
		UserCode:     category.UserCode,
		UserName:     category.UserName,
	}
}

func ChannelProtoToResponse(ctx context.Context, channel *platformgame.GameChannelInfo) *types.GameChannelResp {
	lang := i18n.Lang(ctx, nil)
	// 组装分类列表（调用TG翻译分类名称）
	categoryCodeInfoList := make([]types.CategoryInfo, 0, len(channel.CategoryCodeInfoList))
	for _, categoryCodeInfo := range channel.CategoryCodeInfoList {
		name := categoryCodeInfo.Name
		if val, ok := categoryCodeInfo.NameI18N[lang]; ok && val != "" {
			name = val
		}
		categoryCodeInfoList = append(categoryCodeInfoList, types.CategoryInfo{
			Code: categoryCodeInfo.CategoryCode,
			Name: name,
		})
	}
	return &types.GameChannelResp{
		ID:            channel.Id,
		ChannelCode:   channel.ChannelCode,
		ProviderCount: channel.ProviderCount,
		GameCount:     channel.GameCount,
		LoadType:      channel.LoadType,
		CategoryList:  categoryCodeInfoList,
		Name:          channel.Name,
		SortNo:        int32(channel.SortNo),
		Status:        int16(channel.Status),
		UpdatedAt:     channel.UpdatedAt,
		CreatedAt:     channel.CreatedAt,
		IsDeleted:     int16(channel.IsDeleted),
		UserCode:      channel.UserCode,
		UserName:      channel.UserName,
	}
}

func CheckpointProtoToResponse(checkpoint *platformgame.GameSyncCheckpointInfo) *types.GameSyncCheckpointResp {
	return &types.GameSyncCheckpointResp{
		ID:               checkpoint.Id,
		SyncScope:        checkpoint.SyncScope,
		CheckpointValue:  checkpoint.CheckpointValue,
		RemoteTotal:      checkpoint.RemoteTotal,
		LocalTotal:       checkpoint.LocalTotal,
		CreatedCount:     checkpoint.CreatedCount,
		UpdatedCount:     checkpoint.UpdatedCount,
		DeletedCount:     checkpoint.DeletedCount,
		FailedCount:      checkpoint.FailedCount,
		Progress:         int16(checkpoint.Progress),
		SyncStatus:       int16(checkpoint.SyncStatus),
		LastSyncAt:       checkpoint.LastSyncAt,
		LastSuccessAt:    checkpoint.LastSuccessAt,
		LastErrorMessage: checkpoint.LastError,
		UserCode:         checkpoint.UserCode,
		UserName:         checkpoint.UserName,
		CreatedAt:        checkpoint.CreatedAt,
		UpdatedAt:        checkpoint.UpdatedAt,
	}
}

func GameProtoToResponse(ctx context.Context, game *platformgame.GameInfo) *types.GameResp {
	lang := i18n.Lang(ctx, nil)
	categoryName := game.CategoryCodeInfo.Name
	if val, ok := game.CategoryCodeInfo.NameI18N[lang]; ok && val != "" {
		categoryName = val
	}
	providerName := game.ProviderName
	channelName := game.ChannelName
	gameCurrencyInfo := []types.GameCurrencyInfo{}
	for _, currencyCode := range game.CurrencyCodeList {
		currencyNameKey := fmt.Sprintf("base.currency.%s.name", strings.ToLower(currencyCode))
		currency := types.GameCurrencyInfo{
			CurrencyCode: currencyCode,
			CurrencyName: utils.TGPlatformBase(ctx, currencyNameKey),
		}
		gameCurrencyInfo = append(gameCurrencyInfo, currency)
	}
	tagList := []types.GameTag{}
	for _, tagData := range game.TagList {
		tag := types.GameTag{
			ID:   tagData.Id,
			Name: tagData.Name,
		}
		namei18n := tagData.NameI18N
		if val, ok := namei18n[lang]; ok && val != "" {
			tag.Name = val
		}
		tagList = append(tagList, tag)
	}
	return &types.GameResp{
		ID:               game.Id,
		GameCode:         game.GameCode,
		Name:             game.Name,
		SortNo:           int32(game.SortNo),
		Status:           int16(game.Status),
		ImageUrl:         game.ImageUrl,
		CategoryName:     categoryName,
		ProviderName:     providerName,
		ChannelName:      channelName,
		CategoryCode:     game.CategoryCode,
		ProviderCode:     game.ProviderCode,
		ChannelCode:      game.ChannelCode,
		GameCurrencyInfo: gameCurrencyInfo,
		ProviderKey:      game.ProviderKey,
		SupportsEmbed:    game.SupportsEmbed,
		SupportsRedirect: game.SupportsRedirect,
		TagList:          tagList,
		UpdatedAt:        game.UpdatedAt,
		CreatedAt:        game.CreatedAt,
		IsDeleted:        int16(game.IsDeleted),
		UserCode:         game.UserCode,
		UserName:         game.UserName,
	}
}

func ProviderProtoToResponse(ctx context.Context, provider *platformgame.ProviderInfo) *types.GameProviderResp {
	return &types.GameProviderResp{
		ID:           provider.Id,
		ProviderCode: provider.ProviderCode,
		ChannelCode:  provider.ChannelCode,
		Abbreviation: provider.Abbreviation,
		Name:         provider.ProviderName,
		ChannelName:  provider.ChannelName,
		SortNo:       int32(provider.SortNo),
		Status:       int16(provider.Status),
		LogoUrl:      provider.LogoUrl,
		Settings:     ProviderSettingsProtoToResponse(ctx, provider.Settings),
		UpdatedAt:    provider.UpdatedAt,
		CreatedAt:    provider.CreatedAt,
		IsDeleted:    int16(provider.IsDeleted),
		UserCode:     provider.UserCode,
		UserName:     provider.UserName,
	}
}

func ProviderSettingsProtoToResponse(ctx context.Context, settings *platformgame.GameProviderSettings) types.GameProviderSettings {
	if settings == nil {
		return types.GameProviderSettings{}
	}
	if settings.AllowedCountries == nil {
		settings.AllowedCountries = []string{}
	}
	if settings.BlockedCountries == nil {
		settings.BlockedCountries = []string{}
	}
	allowedCountries := []types.CountryInfo{}
	blockedCountries := []types.CountryInfo{}
	for _, countryCode := range settings.AllowedCountries {
		allowedCountries = append(allowedCountries, types.CountryInfo{
			Code: countryCode,
			Name: utils.TGPlatformBase(ctx, fmt.Sprintf("base.region.%s.name", strings.ToLower(countryCode))),
		})
	}
	for _, countryCode := range settings.BlockedCountries {
		blockedCountries = append(blockedCountries, types.CountryInfo{
			Code: countryCode,
			Name: utils.TGPlatformBase(ctx, fmt.Sprintf("base.region.%s.name", strings.ToLower(countryCode))),
		})
	}
	return types.GameProviderSettings{
		AllowedCountries: allowedCountries,
		BlockedCountries: blockedCountries,
	}
}

// GameHomepageLayoutProtoToResponse converts proto to API response
func GameHomepageLayoutProtoToResponse(ctx context.Context, layout *platformgame.GameHomepageLayoutInfo) *types.GameHomepageLayoutInfo {
	if layout == nil {
		return nil
	}
	lang := i18n.Lang(ctx, nil)
	sections := []map[string]interface{}{}
	for _, item := range layout.Sections {
		sectionObj := map[string]interface{}{}
		jsonData, err := json.Marshal(item)
		if err != nil {
			logx.Errorf("Failed to marshal section item: %v", err)
			continue
		}
		err = json.Unmarshal(jsonData, &sectionObj)
		if err != nil {
			logx.Errorf("Failed to unmarshal section item: %v", err)
			continue
		}
		sectionObj["name"] = item.NameI18N[lang]
		sections = append(sections, sectionObj)
	}
	sectionsbytes, err := json.Marshal(sections)
	if err != nil {
		logx.Errorf("Failed to marshal sections: %v", err)
	}
	nameKey := fmt.Sprintf("%s.%s.name", constant.GameHomepageLayoutBiz, layout.Code)
	name := utils.TGPlatformGame(ctx, nameKey)
	return &types.GameHomepageLayoutInfo{
		ID:        layout.Id,
		Code:      layout.Code,
		Name:      name,
		Status:    int32(layout.Status),
		Sections:  string(sectionsbytes),
		UserCode:  layout.UserCode,
		UserName:  layout.UserName,
		CreatedAt: layout.CreatedAt,
		UpdatedAt: layout.UpdatedAt,
	}
}

// convertDeletedAtToIsDeleted 将 deleted_at 时间戳转换为 is_deleted 标志
// deleted_at = 0 表示未删除，> 0 表示已删除
func convertDeletedAtToIsDeleted(deletedAt int64) int32 {
	if deletedAt == 0 {
		return 0
	}
	return 1
}

// GameTagProtoToInfo 将游戏标签 proto 转换为 API 类型的 GameTagInfo
func GameTagProtoToInfo(ctx context.Context, tag *platformgame.GameTagInfo) *types.GameTagInfo {
	if tag == nil {
		return nil
	}

	return &types.GameTagInfo{
		Id:            tag.Id,
		Name:          tag.Name,
		NameI18n:      tag.NameI18N,
		MatchKeywords: tag.MatchKeywords,
		SortNo:        int64(tag.SortNo),
		Status:        int64(tag.Status),
		GameCount:     tag.GameCount,
		Source:        tag.Source,
		DeletedAt:     tag.DeletedAt,
		UserCode:      tag.UserCode,
		UserName:      tag.UserName,
		CreatedAt:     tag.CreatedAt,
		UpdatedAt:     tag.UpdatedAt,
	}
}
