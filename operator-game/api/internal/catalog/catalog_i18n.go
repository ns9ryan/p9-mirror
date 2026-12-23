package catalog

import (
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/rpc/coreclient"
)

const i18nGroupGame = "game" // 游戏管理多语言分组

func langSeeds() []*coreclient.CreateI18NLangReq {
	return []*coreclient.CreateI18NLangReq{
		{Lang: i18n.LangZH, Name: "简体中文", SortNo: 1},
		{Lang: i18n.LangHK, Name: "繁體中文", SortNo: 2},
		{Lang: i18n.LangEN, Name: "English", SortNo: 3},
	}
}

func menuI18n(i18nCode string) []*coreclient.I18NItem {
	var out []*coreclient.I18NItem
	add := func(key, zh, hk, en string) {
		out = append(out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupMenu, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupMenu, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupMenu, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}
	add("menu.route.game", "游戏管理", "遊戲管理", "Game Management")
	add("menu.route.gameCategory", "游戏分类", "遊戲分類", "Game Category")
	add("menu.route.gameChannel", "游戏渠道", "遊戲渠道", "Game Channel")
	add("menu.route.gameManufacturer", "游戏厂商", "遊戲廠商", "Game Manufacturer")
	add("menu.route.gameIndie", "独立游戏", "獨立遊戲", "Indie Game")
	add("menu.route.gameTag", "游戏标签", "遊戲標籤", "Game Tag")
	add("menu.route.gameHomepageLayout", "首页版面", "首頁版面", "Game Homepage Layout")
	add("menu.route.gameSyncList", "游戏同步列表", "遊戲同步列表", "Game Sync List")
	return out
}

func apiI18n(i18nCode string) []*coreclient.I18NItem {
	var out []*coreclient.I18NItem
	add := func(key, zh, hk, en string) {
		out = append(out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupAPI, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupAPI, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupAPI, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}
	add("api.gameCategoryList", "游戏分类列表", "遊戲分類列表", "Game Category list")
	add("api.gameChannelList", "游戏渠道列表", "遊戲渠道列表", "Game Channel list")
	add("api.gameHomepageLayoutList", "首页版面列表", "首頁版面列表", "Game Homepage Layout list")
	add("api.gameProviderList", "游戏厂商列表", "遊戲廠商列表", "Game Provider list")
	add("api.gameTagList", "游戏标签列表", "遊戲標籤列表", "Game Tag list")
	add("api.gameList", "游戏列表", "遊戲列表", "Game list")
	add("api.gameCategoryUpdate", "更新游戏分类", "更新遊戲分類", "Update Game Category")
	add("api.gameChannelUpdate", "更新游戏渠道", "更新遊戲渠道", "Update Game Channel")
	add("api.gameProviderUpdate", "更新游戏厂商", "更新遊戲廠商", "Update Game Provider")
	add("api.gameUpdate", "更新游戏", "更新遊戲", "Update Game")
	add("api.gameHomepageLayoutUpdate", "更新首页版面", "更新首頁版面", "Update Game Homepage Layout")
	return out
}

func gameI18n(i18nCode string) []*coreclient.I18NItem {
	var out []*coreclient.I18NItem
	add := func(key, zh, hk, en string) {
		out = append(out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18nGroupGame, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18nGroupGame, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18nGroupGame, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}
	add("game.category.BD.name", "棋牌", "棋牌", "Board Game")
	add("game.category.FH.name", "捕鱼", "捕魚", "Fishing Game")
	add("game.category.GM.name", "电子", "電子", "Electronic Game")
	add("game.category.SP.name", "体育", "體育", "Sports Game")
	add("game.category.LT.name", "彩票", "彩票", "Lottery")
	add("game.category.VD.name", "视讯", "視訊", "Video Game")
	add("game.category.OT.name", "其他", "其他", "Other")

	add("game.homepagelayout.LOBBY.name", "大厅", "大廳", "Lobby")
	add("game.homepagelayout.ELECTRONIC.name", "电子", "電子", "Electronic")
	add("game.homepagelayout.SPORTS.name", "体育", "體育", "Sports")
	return out
}
