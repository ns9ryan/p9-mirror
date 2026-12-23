package catalog

import (
	"net/http"

	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/rpc/coreclient"
)

// maintenanceMenus 登记系统维护目录和本站分站维护页面，父目录一同提供，独立启动登记不依赖其他服务种子。
func maintenanceMenus() []*coreclient.RegisterMenuReq {
	return []*coreclient.RegisterMenuReq{
		{
			Name:     "SystemMaintenance",            // 系统维护目录的稳定名称，后续同目录菜单可复用。
			Title:    "menu.route.systemMaintenance", // 菜单三语言标题。
			Path:     "/maintenance",                 // 新维护目录路由，独立于系统管理和分站管理。
			MenuType: menuTypeDir,                    // 目录不绑定页面组件。
			Sort:     60,                             // 位于现有调度中心之后。
		},
		{
			Name:       "OperatorMaintenance",            // 分站维护页面的稳定名称。
			Title:      "menu.route.operatorMaintenance", // 显示分站维护，不混入会员通知。
			Path:       "/maintenance/operator",          // 前端接入分站维护页面的约定路由。
			Component:  "maintenance/operator/index",     // 前端需提供此页面组件，不带.vue后缀。
			MenuType:   menuTypeMenu,                     // 仅登记当前分站维护页面。
			ParentName: "SystemMaintenance",              // 按名称关联父目录，避免写死数据库ID。
			Sort:       3,                                // 为同目录的游戏和平台维护预留前序，不创建它们的菜单。
		},
		{
			Name:       "OperatorMaintenanceSave",            // 设置、开放和踢线共用维护写权限。
			Title:      "menu.route.operatorMaintenanceSave", // 维护操作按钮标题。
			MenuType:   menuTypeButton,                       // 按钮不作为侧边栏页面。
			Permission: "operator-maintenance:save",          // 前端维护操作权限标识。
			ParentName: "OperatorMaintenance",                // 挂在本站维护页面下。
			Sort:       1,                                    // 页面操作排序。
		},
		{
			Name:       "OperatorMaintenanceLogs",            // 维护日志查看按钮。
			Title:      "menu.route.operatorMaintenanceLogs", // 日志按钮三语言标题。
			MenuType:   menuTypeButton,                       // 日志由页面调用现有接口展示。
			Permission: "operator-maintenance:logs",          // 前端查看历史日志的权限标识。
			ParentName: "OperatorMaintenance",                // 与维护操作共用页面父级。
			Sort:       2,                                    // 维护操作之后。
		},
	}
}

// maintenanceAPIs 维护业务归总站分站管理服务，沿用原维护路径与权限名称。
func maintenanceAPIs() []*coreclient.CreateApiReq {
	return []*coreclient.CreateApiReq{
		{
			Path:        "/operator-maintenance/save",    // 本站后台维护设置、开放和管理员踢线。
			Method:      http.MethodPost,                 // 单条及批量共用写接口。
			Description: "api.operatorMaintenanceSave",   // 独立维护操作权限。
			ApiGroup:    "api.group.operatorMaintenance", // 分站后台维护分组。
			ServiceName: "platform-operator-api",         // 总站维护入口。
		},
		{
			Path:        "/operator-maintenance/list",    // 分站资料及维护计划列表。
			Method:      http.MethodPost,                 // JSON分页和搜索。
			Description: "api.operatorMaintenanceList",   // 独立查看权限。
			ApiGroup:    "api.group.operatorMaintenance", // 维护分组。
			ServiceName: "platform-operator-api",         // 当前API。
		},
		{
			Path:        "/operator-maintenance/logs",    // 维护操作历史。
			Method:      http.MethodPost,                 // JSON分页。
			Description: "api.operatorMaintenanceLogs",   // 独立日志权限。
			ApiGroup:    "api.group.operatorMaintenance", // 维护分组。
			ServiceName: "platform-operator-api",         // 当前API。
		},
	}
}

// maintenanceI18n 菜单归menu分组、接口归api分组，复用本站原有三语言构造函数。
func maintenanceI18n() []*coreclient.I18NItem {
	var result []*coreclient.I18NItem
	// 目录、页面和按钮的翻译随本服务登记，不依赖前端写死中文或其他服务先启动。
	addI18n(&result, i18n.GroupMenu, "menu.route.systemMaintenance", "系统维护", "系統維護", "System maintenance")
	addI18n(&result, i18n.GroupMenu, "menu.route.operatorMaintenance", "分站维护", "分站維護", "Operator maintenance")
	addI18n(&result, i18n.GroupMenu, "menu.route.operatorMaintenanceSave", "维护操作", "維護操作", "Manage maintenance")
	addI18n(&result, i18n.GroupMenu, "menu.route.operatorMaintenanceLogs", "维护日志", "維護日誌", "Maintenance logs")
	texts := map[string][3]string{
		"api.group.operatorMaintenance": {"分站后台维护", "分站後台維護", "Operator maintenance"},
		"api.operatorMaintenanceSave":   {"设置分站后台维护", "設定分站後台維護", "Manage operator maintenance"},
		"api.operatorMaintenanceList":   {"查询分站后台维护", "查詢分站後台維護", "List operator maintenance"},
		"api.operatorMaintenanceLogs":   {"查看分站维护日志", "查看分站維護日誌", "View maintenance logs"},
	}
	for key, values := range texts {
		for index, lang := range []string{i18n.LangZH, i18n.LangHK, i18n.LangEN} {
			result = append(result, &coreclient.I18NItem{
				I18NCode:  i18n.CodePlatform, // 总站权限翻译。
				I18NGroup: i18n.GroupAPI,     // API权限目录。
				TransKey:  key,               // 与接口描述对应。
				Lang:      lang,              // 简体、繁体、英文。
				Value:     values[index],     // 当前语言文字。
			})
		}
	}
	return result
}
