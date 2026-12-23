package homepage_layout

import (
	"context"

	"oa.98ent.com/p9/member-h5-api/internal/middleware"
	"oa.98ent.com/p9/member-h5-api/internal/types"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

// GameHomepageLayoutProtoToResponse 将 proto GameHomepageLayoutInfo 转换为 API GameHomepageLayoutResp
// 包含翻译逻辑：根据请求上下文中的语言设置，从多语言字段中选择对应的文本
func GameHomepageLayoutProtoToResponse(ctx context.Context, layout *pb.GameHomepageLayoutInfo, countryCode, countryName string) *types.GameHomepageLayoutResp {
	if layout == nil {
		logx.WithContext(ctx).Errorf("[GameHomepageLayoutProtoToResponse] layout is nil, countryCode=%s, countryName=%s", countryCode, countryName)
		return nil
	}

	var sections []types.SectionResp
	// 从 context 中获取请求头中传入的语言参数（x-lang）
	lang := middleware.GetLang(ctx)
	logger := logx.WithContext(ctx)
	logger.Infof("[GameHomepageLayoutProtoToResponse] start convert: layoutId=%d, code=%s, sections=%d, lang=%s, countryCode=%s, countryName=%s",
		layout.Id, layout.Code, len(layout.Sections), lang, countryCode, countryName)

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
				Image:    game.Image,
				Name:     game.Name,
			})
		}

		var activities []types.SectionActivityResp
		for _, activity := range section.Activities {
			activities = append(activities, types.SectionActivityResp{
				ActivityId: activity.ActivityId,
				SortNo:     activity.SortNo,
			})
		}

		// 根据请求的语言获取对应的名称，如果没有则使用第一个可用的名称或空字符串
		name := ""
		if section.NameI18N != nil && len(section.NameI18N) > 0 {
			// 优先返回指定语言的名称（如：zh-CN、en 等），否则返回第一个可用的名称
			if val, ok := section.NameI18N[lang]; ok && val != "" {
				name = val
			} else {
				logger.Infof("[GameHomepageLayoutProtoToResponse] section name fallback: sectionCode=%s, lang=%s, i18nCount=%d",
					section.SectionCode, lang, len(section.NameI18N))
				// 如果没有指定语言，取任意一个可用的名称
				for _, v := range section.NameI18N {
					if v != "" {
						name = v
						break
					}
				}
			}
		}

		sections = append(sections, types.SectionResp{
			SectionCode:   section.SectionCode,
			ComponentType: section.ComponentType,
			Name:          name,
			NameI18n:      section.NameI18N,
			SortNo:        section.SortNo,
			Status:        section.Status,
			Config:        configs,
			Games:         games,
			Activities:    activities,
		})

		logger.Infof("[GameHomepageLayoutProtoToResponse] section converted: sectionCode=%s, games=%d, activities=%d, configs=%d",
			section.SectionCode, len(games), len(activities), len(configs))
	}

	logger.Infof("[GameHomepageLayoutProtoToResponse] convert done: layoutId=%d, code=%s, outputSections=%d",
		layout.Id, layout.Code, len(sections))

	return &types.GameHomepageLayoutResp{
		ID:          layout.Id,
		Code:        layout.Code,
		Status:      layout.Status,
		Sections:    sections,
		CountryCode: countryCode,
		CountryName: countryName,
	}
}
