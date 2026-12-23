package catalog

import (
	"net/http"

	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/rpc/coreclient"
)

// registerRequest 构造总站通知菜单、接口及翻译；这里只组装数据，实际登记由Register调用Core完成。
func registerRequest() *coreclient.RegisterCatalogReq {
	return &coreclient.RegisterCatalogReq{
		Menus: menus(), // 复用已有包网服务和通知推送的名称、路径及组件。
		Apis: []*coreclient.CreateApiReq{
			{
				Path:        "/admin/notice/create", // 与总站创建通知路由一致。
				Method:      http.MethodPost,        // JSON创建请求。
				Description: "api.noticeCreate",     // 创建通知名称翻译。
				ApiGroup:    "api.group.notice",     // 通知分组名称翻译。
				ServiceName: "platform-message-api", // 总站消息API。
			},
			{
				Path:        "/admin/notice/list",   // 总站发送记录查询路由。
				Method:      http.MethodPost,        // JSON分页及筛选请求。
				Description: "api.noticeList",       // 列表名称翻译。
				ApiGroup:    "api.group.notice",     // 与创建接口同一通知分组。
				ServiceName: "platform-message-api", // 本服务的总站权限目录。
			},
		},
		I18N: append(apiI18n(), menuI18n()...), // 总站菜单及接口的简体、繁体、英文名称。
	}
}

// menus 登记包网服务目录及通知推送页面；Core按Name创建或更新，并按ParentName关联父菜单。
func menus() []*coreclient.RegisterMenuReq {
	return []*coreclient.RegisterMenuReq{
		{
			Name:     "packageNetService",            // 复用已有父目录名称，避免重复创建。
			Title:    "menu.route.packageNetService", // 父目录标题的三语言翻译键。
			MenuType: 0,                              // 0表示目录，不绑定页面组件。
			Path:     "/packageNetService",           // 现有前端父级路由。
			Sort:     100,                            // 保持现有目录排序。
		},
		{
			Name:       "pushNotification",                         // 复用已有通知页面名称。
			Title:      "menu.route.pushNotification",              // 通知页面标题的三语言翻译键。
			MenuType:   1,                                          // 1表示页面菜单，默认显示并启用。
			Path:       "/packageNetService/pushNotification",      // 保持已对接的通知页面路由。
			Component:  "packageNetService/pushNotification/index", // 现有前端页面组件，不带文件扩展名。
			ParentName: "packageNetService",                        // 按父目录名称关联，不写死数据库ID。
			Sort:       0,                                          // 保持现有子菜单排序。
		},
	}
}

// menuI18n 提供通知菜单三语言标题；使用菜单分组，与接口说明分组区分。
func menuI18n() []*coreclient.I18NItem {
	texts := map[string][3]string{
		"menu.route.packageNetService": {"包网服务", "包網服務", "Platform services"},
		"menu.route.pushNotification":  {"通知推送", "通知推送", "Notification push"},
	}
	var items []*coreclient.I18NItem
	for key, values := range texts {
		for index, lang := range []string{i18n.LangZH, i18n.LangHK, i18n.LangEN} {
			items = append(items, &coreclient.I18NItem{
				I18NCode:  i18n.CodePlatform, // 只登记总站菜单翻译。
				I18NGroup: i18n.GroupMenu,    // 前端菜单标题读取的翻译分组。
				TransKey:  key,               // 与菜单Title使用的翻译键对应。
				Lang:      lang,              // 简体、繁体或英文。
				Value:     values[index],     // 当前语言的菜单标题。
			})
		}
	}
	return items
}

// apiI18n 提供通知分组、创建及列表接口名称，由Core登记时写入或补齐。
func apiI18n() []*coreclient.I18NItem {
	texts := map[string][3]string{
		"api.group.notice": {"通知管理", "通知管理", "Notifications"},
		"api.noticeCreate": {"创建通知", "建立通知", "Create notification"},
		"api.noticeList":   {"通知发送记录", "通知傳送記錄", "Notification history"},
	}
	var items []*coreclient.I18NItem
	for key, values := range texts {
		for index, lang := range []string{i18n.LangZH, i18n.LangHK, i18n.LangEN} {
			items = append(items, &coreclient.I18NItem{
				I18NCode:  i18n.CodePlatform, // 仅总站权限目录。
				I18NGroup: i18n.GroupAPI,     // 接口翻译分组。
				TransKey:  key,               // 对应接口描述或分组。
				Lang:      lang,              // 中、繁、英语言。
				Value:     values[index],     // 当前语言的显示名称。
			})
		}
	}
	return items
}
