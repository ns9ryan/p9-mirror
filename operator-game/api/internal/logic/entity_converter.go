package logic

import (
	"context"
	"fmt"
	"strings"

	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/operator-game/api/internal/types"
	"oa.98ent.com/p9/operator-game/api/internal/utils"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

// CategoryProtoToResponse 将 proto GameCategoryInfo 转换为 API GameCategoryResp
func CategoryProtoToResponse(ctx context.Context, category *pb.GameCategoryInfo) *types.GameCategoryResp {
	lang := i18n.Lang(ctx, nil)
	name := category.Name
	if val, ok := category.NameI18N[lang]; ok && val != "" {
		name = val
	}
	return &types.GameCategoryResp{
		ID:           category.Id,
		CategoryCode: category.CategoryCode,
		Name:         name,
		SortNo:       category.SortNo,
		Status:       category.Status,
		CreatedAt:    category.CreatedAt,
		UpdatedAt:    category.UpdatedAt,
	}
}

// ChannelProtoToResponse 将 proto GameChannelInfo 转换为 API GameChannelResp
func ChannelProtoToResponse(ctx context.Context, channel *pb.GameChannelInfo) *types.GameChannelResp {
	// 转换分类列表
	var categoryList []types.GameCategory
	for _, categoryCodeInfo := range channel.CategoryCodeInfoList {
		lang := i18n.Lang(ctx, nil)
		name := categoryCodeInfo.Name
		if val, ok := categoryCodeInfo.NameI18N[lang]; ok && val != "" {
			name = val
		}
		categoryList = append(categoryList, types.GameCategory{
			CategoryCode: categoryCodeInfo.Code,
			Name:         name,
		})
	}

	return &types.GameChannelResp{
		ID:            channel.Id,
		ChannelCode:   channel.ChannelCode,
		ProviderCount: channel.ProviderCount,
		GameCount:     channel.GameCount,
		CategoryList:  categoryList,
		Name:          channel.Name,
		SortNo:        channel.SortNo,
		LoadType:      channel.LoadType,
		Status:        channel.Status,
		CreatedAt:     channel.CreatedAt,
		UpdatedAt:     channel.UpdatedAt,
	}
}

// ProviderProtoToResponse 将 proto ProviderInfo 转换为 API GameProviderResp
func ProviderProtoToResponse(ctx context.Context, provider *pb.ProviderInfo) *types.GameProviderResp {
	providerName := provider.ProviderName
	channelName := ""
	if provider.ChannelCode != "" {
		channelName = provider.ChannelName
	}
	settings := types.GameProviderSettings{}
	if provider.Settings != nil {
		for _, countryCode := range provider.Settings.AllowedCountries {
			settings.AllowedCountries = append(settings.AllowedCountries, types.CountryInfo{
				Code: countryCode,
				Name: utils.TGOperatorBase(ctx, fmt.Sprintf("base.region.%s.name", strings.ToLower(countryCode))),
			})
		}
		for _, countryCode := range provider.Settings.BlockedCountries {
			settings.BlockedCountries = append(settings.BlockedCountries, types.CountryInfo{
				Code: countryCode,
				Name: utils.TGOperatorBase(ctx, fmt.Sprintf("base.region.%s.name", strings.ToLower(countryCode))),
			})
		}
	}
	return &types.GameProviderResp{
		ID:           provider.Id,
		ProviderCode: provider.ProviderCode,
		ChannelCode:  provider.ChannelCode,
		Abbreviation: provider.Abbreviation,
		Settings:     settings,
		ProviderName: providerName,
		ChannelName:  channelName,
		LogoUrl:      provider.LogoUrl,
		SortNo:       provider.SortNo,
		Status:       provider.Status,
		CreatedAt:    provider.CreatedAt,
		UpdatedAt:    provider.UpdatedAt,
	}
}

// GameProtoToResponse 将 proto GameInfo 转换为 API GameResp
func GameProtoToResponse(ctx context.Context, game *pb.GameInfo) *types.GameResp {
	lang := i18n.Lang(ctx, nil)
	categoryName := ""
	if game.CategoryCodeInfo != nil {
		categoryName = game.CategoryCodeInfo.Name
		if val, ok := game.CategoryCodeInfo.NameI18N[lang]; ok && val != "" {
			categoryName = val
		}
	}
	providerName := game.ProviderName
	channelName := game.ChannelName
	gameCurrencyList := []types.GameCurrencyInfo{}
	for _, code := range game.CurrencyCodeList {
		currencyNameKey := fmt.Sprintf("base.currency.%s.name", strings.ToLower(code))
		currency := types.GameCurrencyInfo{
			Code: code,
			Name: utils.TGOperatorBase(ctx, currencyNameKey),
		}
		gameCurrencyList = append(gameCurrencyList, currency)
	}
	tagList := []types.GameTag{}
	for _, tagData := range game.TagList {
		tag := types.GameTag{
			ID:   tagData.Id,
			Name: tagData.Name,
		}
		if val, ok := tagData.NameI18N[lang]; ok && val != "" {
			tag.Name = val
		}
		tagList = append(tagList, tag)
	}
	return &types.GameResp{
		ID:               game.Id,
		GameCode:         game.GameCode,
		Name:             game.Name,
		Status:           game.Status,
		CategoryCode:     game.CategoryCode,
		ProviderCode:     game.ProviderCode,
		ChannelCode:      game.ChannelCode,
		CategoryName:     categoryName,
		ProviderName:     providerName,
		ChannelName:      channelName,
		ProviderKey:      game.ProviderKey,
		CurrencyList:     gameCurrencyList,
		TagList:          tagList,
		ImageUrl:         game.ImageUrl,
		SortNo:           game.SortNo,
		SupportsEmbed:    game.SupportsEmbed,
		SupportsRedirect: game.SupportsRedirect,
		CreatedAt:        game.CreatedAt,
		UpdatedAt:        game.UpdatedAt,
	}
}

// GameHomepageLayoutProtoToResponse 将 proto GameHomepageLayoutInfo 转换为 API GameHomepageLayoutResp
func GameHomepageLayoutProtoToResponse(ctx context.Context, layout *pb.GameHomepageLayoutInfo) *types.GameHomepageLayoutResp {
	var sections []types.SectionResp
	lang := i18n.Lang(ctx, nil)
	for _, section := range layout.Sections {
		var configs []types.SectionConfigResp
		for _, config := range section.Config {
			configResp := types.SectionConfigResp{
				DoubleDisplay: config.DoubleDisplay,
			}
			if config.ExclusiveProvider != nil {
				configResp.ExclusiveProvider = &types.ExclusiveProviderSettingResp{
					Image:        config.ExclusiveProvider.Image,
					CategoryCode: config.ExclusiveProvider.CategoryCode,
					ProviderCode: config.ExclusiveProvider.ProviderCode,
					ChannelCode:  config.ExclusiveProvider.ChannelCode,
					GameCode:     config.ExclusiveProvider.GameCode,
					Status:       config.ExclusiveProvider.Status,
				}
			}
			configs = append(configs, configResp)
		}

		var games []types.SectionGameResp
		for _, game := range section.Games {
			games = append(games, types.SectionGameResp{
				GameCode: game.GameCode,
				SortNo:   game.SortNo,
			})
		}

		var activities []types.SectionActivityResp
		for _, activity := range section.Activities {
			activities = append(activities, types.SectionActivityResp{
				ActivityId: activity.ActivityId,
				SortNo:     activity.SortNo,
			})
		}
		name := ""
		if val, ok := section.NameI18N[lang]; ok && val != "" {
			name = val
		}

		sections = append(sections, types.SectionResp{
			SectionCode:     section.SectionCode,
			ComponentType:   section.ComponentType,
			Name:            name,
			NameI18n:        section.NameI18N,
			Logo:            section.Logo,
			SortNo:          section.SortNo,
			Status:          section.Status,
			Config:          configs,
			Games:           games,
			Activities:      activities,
			InheritPlatform: section.InheritPlatform,
		})
	}

	return &types.GameHomepageLayoutResp{
		ID:        layout.Id,
		Code:      layout.Code,
		Status:    layout.Status,
		Sections:  sections,
		UserCode:  layout.UserCode,
		UserName:  layout.UserName,
		CreatedAt: layout.CreatedAt,
		UpdatedAt: layout.UpdatedAt,
	}
}

// GameTagProtoToResponse 将 proto GameTagInfo 转换为 API GameTagInfo
func GameTagProtoToResponse(ctx context.Context, tag *pb.GameTagInfo) *types.GameTagInfo {
	lang := i18n.Lang(ctx, nil)
	if len(tag.NameI18N) > 0 {
		if val, ok := tag.NameI18N[lang]; ok && val != "" {
			tag.Name = val
		}
	}

	return &types.GameTagInfo{
		ID:            tag.Id,
		Name:          tag.Name,
		MatchKeywords: tag.MatchKeywords,
		Status:        tag.Status,
		SortNo:        tag.SortNo,
		CreatedAt:     tag.CreatedAt,
		UpdatedAt:     tag.UpdatedAt,
		UserCode:      tag.UserCode,
		UserName:      tag.UserName,
	}
}
