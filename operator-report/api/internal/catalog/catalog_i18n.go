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
	add("menu.route.dashboard", "工作台", "工作台", "Dashboard")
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
	add("api.dashboardGetMemberGrowthTrend", "获取会员增长趋势", "獲取會員增長趨勢", "Get Member Growth Trend")
	add("api.dashboardGetMemberSummary", "获取会员汇总", "獲取會員匯總", "Get Member Summary")
	return out
}
