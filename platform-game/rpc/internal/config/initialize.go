package config

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

// InitializeGameHomepageLayoutData 初始化游戏首页版面数据
func InitializeGameHomepageLayoutData(db *ent.Client) {
	ctx := context.Background()

	// 检查表是否有数据
	count, err := db.GameHomepageLayout.Query().Count(ctx)
	if err != nil {
		logx.Errorf("检查游戏首页版面数据失败: %v", err)
		return
	}

	if count > 0 {
		logx.Info("游戏首页版面数据已存在，跳过初始化")
		return
	}

	logx.Info("游戏首页版面数据不存在，准备插入默认数据...")

	// 默认数据（已转换为 ent schema 格式）
	defaultLayouts := getDefaultGameHomepageLayouts()

	for _, layout := range defaultLayouts {
		_, err := db.GameHomepageLayout.Create().
			SetID(layout.ID).
			SetCode(layout.Code).
			SetStatus(layout.Status).
			SetSections(layout.Sections).
			SetUserName(layout.UserName).
			Save(ctx)
		if err != nil {
			logx.Errorf("插入游戏首页版面数据失败 (code=%s): %v", layout.Code, err)
		} else {
			logx.Infof("成功插入游戏首页版面数据: %s", layout.Code)
		}
	}
}

// getDefaultGameHomepageLayouts 获取默认的游戏首页版面数据
func getDefaultGameHomepageLayouts() []*ent.GameHomepageLayout {
	layouts := make([]*ent.GameHomepageLayout, 0)

	// LOBBY 版面
	lobbyLayout := &ent.GameHomepageLayout{
		ID:       1,
		Code:     "LOBBY",
		Status:   constant.OpenStatus, // 启用
		UserName: "-",
		Sections: []platform_game.Section{
			{
				SectionCode:   "CH1_69062629",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"zh-CN": "热门游戏",
					"en-US": "Popular Games",
					"zh-HK": "熱門遊戲",
					"ms-MY": "Permainan Popular",
				},
				Logo:   constant.HomepageLayoutHotIcon,
				SortNo: 1,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_26234882",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"zh-CN": "真人赌场",
					"en-US": "Casino Live",
					"zh-HK": "真人赌場",
					"ms-MY": "Kasino Langsung",
				},
				SortNo: 2,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_18234714",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"zh-CN": "在线娱乐城",
					"en-US": "Online Casino",
					"zh-HK": "線上娛樂城",
					"ms-MY": "Kasino Dalam Talian",
				},
				SortNo: 3,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_24255630",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"zh-CN": "AI 娱乐",
					"en-US": "AI PLAY",
					"zh-HK": "AI 娛樂",
					"ms-MY": "AI Hiburan",
				},
				SortNo: 4,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_32235008",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"zh-CN": "轮盘",
					"en-US": "Roulette",
					"zh-HK": "輪盤",
					"ms-MY": "Roulette",
				},
				SortNo: 5,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_61339567",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Marbles",
					"zh-CN": "弹珠",
					"zh-HK": "彈珠",
					"ms-MY": "Marbles",
				},
				SortNo: 6,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_34235050",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"zh-CN": "奖池游戏",
					"en-US": "Jackpot",
					"zh-HK": "獎池遊戲",
					"ms-MY": "Jackpot",
				},
				SortNo: 7,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_35235071",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"zh-CN": "麻将",
					"en-US": "Mahjong",
					"zh-HK": "麻將",
					"ms-MY": "Mahjong",
				},
				SortNo: 8,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_36235092",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Poker",
					"zh-CN": "扑克",
					"zh-HK": "撲克",
					"ms-MY": "Poker",
				},
				SortNo: 9,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_30234966",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Fishing",
					"zh-CN": "捕鱼",
					"zh-HK": "捕魚",
					"ms-MY": "Memancing",
				},
				SortNo: 10,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_33235029",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Blackjack",
					"zh-CN": "二十一点",
					"zh-HK": "二十一點",
					"ms-MY": "Blackjack",
				},
				SortNo: 11,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_29234945",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Chess Game",
					"zh-CN": "棋牧",
					"zh-HK": "棋牡",
					"ms-MY": "Permainan Catur",
				},
				SortNo: 12,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_28234924",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Lottery",
					"zh-CN": "彩票",
					"zh-HK": "彩票",
					"ms-MY": "Loteri",
				},
				SortNo: 13,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_31234987",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Rooster Fight",
					"zh-CN": "旦鸡",
					"zh-HK": "鬥隻",
					"ms-MY": "Sabung Ayam",
				},
				SortNo: 14,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH1_62339588",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "MT_CQ9",
					"zh-CN": "MT_CQ9",
					"zh-HK": "MT_CQ9",
					"ms-MY": "MT_CQ9",
				},
				SortNo: 15,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
		},
	}
	layouts = append(layouts, lobbyLayout)

	// ELECTRONIC 版面
	electronicLayout := &ent.GameHomepageLayout{
		ID:       2,
		Code:     "ELECTRONIC",
		Status:   1, // 启用
		UserName: "-",
		Sections: []platform_game.Section{
			{
				SectionCode:   "CH2_81933778",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"zh-CN": "炭门游戏",
					"en-US": "Popular Games",
					"zh-HK": "熱門遊戲",
					"ms-MY": "Permainan Popular",
				},
				SortNo: 1,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_21255567",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Video Slots",
					"zh-CN": "电子老虎机",
					"zh-HK": "電子老虎機",
					"ms-MY": "Mesin Slot Video",
				},
				SortNo: 2,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_41235197",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "PG",
					"zh-CN": "PG",
					"zh-HK": "PG",
					"ms-MY": "PG",
				},
				SortNo: 3,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_20234756",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "KA",
					"zh-CN": "KA",
					"zh-HK": "KA",
					"ms-MY": "KA",
				},
				SortNo: 4,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_22234798",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Mythic Isle",
					"zh-CN": "Mythic Isle",
					"zh-HK": "Mythic Isle",
					"ms-MY": "Mythic Isle",
				},
				SortNo: 5,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_17234693",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "100HP",
					"zh-CN": "100HP",
					"zh-HK": "100HP",
					"ms-MY": "100HP",
				},
				SortNo: 6,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_21234777",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "SG",
					"zh-CN": "SG",
					"zh-HK": "SG",
					"ms-MY": "SG",
				},
				SortNo: 7,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_25234861",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "CQ9",
					"zh-CN": "CQ9",
					"zh-HK": "CQ9",
					"ms-MY": "CQ9",
				},
				SortNo: 8,
				Status: constant.CloseStatus, // 禁用
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_19234735",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Mystic Isle",
					"zh-CN": "Mystic Isle",
					"zh-HK": "Mystic Isle",
					"ms-MY": "Mystic Isle",
				},
				SortNo: 9,
				Status: constant.CloseStatus, // 禁用
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_23234819",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "CFA88",
					"zh-CN": "CFA88",
					"zh-HK": "CFA88",
					"ms-MY": "CFA88",
				},
				SortNo: 10,
				Status: constant.CloseStatus, // 禁用
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_44297630",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Amusnet",
					"zh-CN": "Amusnet",
					"zh-HK": "Amusnet",
					"ms-MY": "Amusnet",
				},
				SortNo: 11,
				Status: constant.CloseStatus, // 禁用
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_45297651",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "AdvantPlay",
					"zh-CN": "AdvantPlay",
					"zh-HK": "AdvantPlay",
					"ms-MY": "AdvantPlay",
				},
				SortNo: 12,
				Status: constant.CloseStatus, // 禁用
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_43297609",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "AskMeSlot",
					"zh-CN": "AskMeSlot",
					"zh-HK": "AskMeSlot",
					"ms-MY": "AskMeSlot",
				},
				SortNo: 13,
				Status: constant.CloseStatus, // 禁用
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_41297567",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Alize Slots",
					"zh-CN": "Alize Slots",
					"zh-HK": "Alize Slots",
					"ms-MY": "Alize Slots",
				},
				SortNo: 14,
				Status: constant.CloseStatus, // 禁用
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH2_42297588",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Alize Mini",
					"zh-CN": "Alize Mini",
					"zh-HK": "Alize Mini",
					"ms-MY": "Alize Mini",
				},
				SortNo: 15,
				Status: constant.CloseStatus, // 禁用
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
		},
	}
	layouts = append(layouts, electronicLayout)

	// SPORTS 版面
	sportsLayout := &ent.GameHomepageLayout{
		ID:       3,
		Code:     "SPORTS",
		Status:   1, // 启用
		UserName: "-",
		Sections: []platform_game.Section{
			{
				SectionCode:   "CH4_38235134",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Top Betby",
					"zh-CN": "顶级 Betby",
					"zh-HK": "頂紛 Betby",
					"ms-MY": "Top Betby",
				},
				SortNo: 1,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH4_39235155",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Lucifier betby",
					"zh-CN": "路西法 betby",
					"zh-HK": "路西治拉 betby",
					"ms-MY": "Lucifier betby",
				},
				SortNo: 2,
				Status: constant.OpenStatus,
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
			{
				SectionCode:   "CH4_40235176",
				ComponentType: "GAME_LIST",
				NameI18N: map[string]string{
					"en-US": "Betby",
					"zh-CN": "Betby",
					"zh-HK": "Betby",
					"ms-MY": "Betby",
				},
				SortNo: 3,
				Status: constant.CloseStatus, // 禁用
				Config: []*platform_game.SectionConfig{
					{
						DoubleDisplay: false,
						ExclusiveProvider: &platform_game.ExclusiveProviderSetting{
							Status: false,
						},
					},
				},
				Games:      []*platform_game.SectionGame{},
				Activities: []*platform_game.SectionActivity{},
			},
		},
	}
	layouts = append(layouts, sportsLayout)

	return layouts
}
