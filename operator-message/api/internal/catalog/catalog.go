package catalog

import (
	"net/http"

	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/rpc/coreclient"
)

// registerRequest 只构造通知接口目录；路径和方法与HTTP路由一致，不含公开探活或菜单。
func registerRequest() *coreclient.RegisterCatalogReq {
	return &coreclient.RegisterCatalogReq{
		Apis: append(memberRecordAPIs(), []*coreclient.CreateApiReq{ // 原接口及新查询均须在Core按角色授权。
			{
				Path:        "/admin/member-notice/create", // 本站管理员给指定会员创建通知。
				Method:      http.MethodPost,               // 事务保存，不等待MQTT或前端回执。
				Description: "api.memberNoticeCreate",      // 手动会员通知创建名称。
				ApiGroup:    "api.group.notice",            // 沿用通知分组。
				ServiceName: "operator-message-api",        // 本API入口。
			},
			{
				Path:        "/admin/notice/list",   // 本站通知列表。
				Method:      http.MethodPost,        // JSON分页参数。
				Description: "api.noticeList",       // 通知列表名称翻译。
				ApiGroup:    "api.group.notice",     // 通知分组翻译。
				ServiceName: "operator-message-api", // 当前API服务。
			},
			{
				Path:        "/admin/notice/detail", // 本站通知详情。
				Method:      http.MethodGet,         // ID使用query。
				Description: "api.noticeDetail",     // 通知详情名称翻译。
				ApiGroup:    "api.group.notice",     // 通知分组翻译。
				ServiceName: "operator-message-api", // 当前API服务。
			},
			{
				Path:        "/admin/notice/unread", // 当前管理员未读数。
				Method:      http.MethodGet,         // 只读查询。
				Description: "api.noticeUnread",     // 未读数名称翻译。
				ApiGroup:    "api.group.notice",     // 通知分组翻译。
				ServiceName: "operator-message-api", // 当前API服务。
			},
			{
				Path:        "/admin/notice/read",   // 当前管理员标记已读。
				Method:      http.MethodPost,        // 写入首次阅读记录。
				Description: "api.noticeRead",       // 标记已读名称翻译。
				ApiGroup:    "api.group.notice",     // 通知分组翻译。
				ServiceName: "operator-message-api", // 当前API服务。
			},
			{
				Path:        "/admin/notice/read-all", // 当前管理员全部已读。
				Method:      http.MethodPost,          // 批量保存个人阅读状态。
				Description: "api.noticeReadAll",      // 全部已读名称翻译。
				ApiGroup:    "api.group.notice",       // 通知分组翻译。
				ServiceName: "operator-message-api",   // 当前API服务。
			},
			{
				Path:        "/admin/notice/clear",  // 当前管理员清空通知。
				Method:      http.MethodPost,        // 只保存个人删除状态。
				Description: "api.noticeClear",      // 清空名称翻译。
				ApiGroup:    "api.group.notice",     // 通知分组翻译。
				ServiceName: "operator-message-api", // 当前API服务。
			},
			{
				Path:        "/admin/notice/session", // 通知专用Cookie会话。
				Method:      http.MethodPost,         // 使用现有访问令牌。
				Description: "api.noticeSession",     // 会话名称翻译。
				ApiGroup:    "api.group.notice",      // 通知分组翻译。
				ServiceName: "operator-message-api",  // 当前API服务。
			},
			{
				Path:        "/admin/notice/ws",     // 浏览器实时通知连接。
				Method:      http.MethodGet,         // WS升级握手。
				Description: "api.noticeSocket",     // 实时连接名称翻译。
				ApiGroup:    "api.group.notice",     // 通知分组翻译。
				ServiceName: "operator-message-api", // 当前API服务。
			},
		}...),
		I18N: apiI18n(), // 沿用总站、分站权限目录的中繁英名称，不授予普通角色权限。
	}
}

// apiI18n 为权限目录提供名称；词条首次写入及后续补齐均由Core原有登记规则处理。
func apiI18n() []*coreclient.I18NItem {
	texts := map[string][3]string{
		"api.group.notice":          {"通知管理", "通知管理", "Notifications"},
		"api.memberNoticeCreate":    {"创建会员通知", "建立會員通知", "Create member notification"},
		"api.memberNoticeDelete":    {"删除会员通知", "刪除會員通知", "Delete member notification"},
		"api.memberNoticeList":      {"查询会员通知发送记录", "查詢會員通知發送記錄", "List member notification records"},
		"api.memberNoticeDetail":    {"查看会员通知正文", "查看會員通知正文", "View member notification content"},
		"api.memberNoticeReceivers": {"查询会员通知投递明细", "查詢會員通知投遞明細", "List notification recipients"},
		"api.noticeList":            {"查看通知列表", "查看通知列表", "List notifications"},
		"api.noticeDetail":          {"查看通知详情", "查看通知詳情", "View notification"},
		"api.noticeUnread":          {"查看未读数量", "查看未讀數量", "View unread count"},
		"api.noticeRead":            {"标记通知已读", "標記通知已讀", "Mark notification as read"},
		"api.noticeReadAll":         {"全部通知已读", "全部通知已讀", "Mark all notifications as read"},
		"api.noticeClear":           {"清空个人通知", "清空個人通知", "Clear personal notifications"},
		"api.noticeSession":         {"建立通知会话", "建立通知會話", "Create notification session"},
		"api.noticeSocket":          {"连接通知推送", "連接通知推送", "Connect to notifications"},
	}
	var items []*coreclient.I18NItem
	for _, code := range []string{i18n.CodePlatform, i18n.CodeOperator} {
		for key, values := range texts {
			for index, lang := range []string{i18n.LangZH, i18n.LangHK, i18n.LangEN} {
				items = append(items, &coreclient.I18NItem{
					I18NCode:  code,          // 权限目录所属业务。
					I18NGroup: i18n.GroupAPI, // 接口目录翻译分组。
					TransKey:  key,           // 与接口描述或分组对应。
					Lang:      lang,          // 中繁英语言。
					Value:     values[index], // 当前语言名称。
				})
			}
		}
	}
	return items
}

// memberRecordAPIs 构造会员通知查询和删除目录，不直接修改角色授权。
func memberRecordAPIs() []*coreclient.CreateApiReq {
	return []*coreclient.CreateApiReq{
		{
			Path:        "/admin/member-notice/delete", // 软删除本站共享会员通知。
			Method:      http.MethodPost,               // 写入删除状态并停止待发送提醒。
			Description: "api.memberNoticeDelete",      // 独立删除权限名称。
			ApiGroup:    "api.group.notice",            // 沿用通知分组。
			ServiceName: "operator-message-api",        // 当前API服务。
		},
		{
			Path:        "/admin/member-notice/detail", // 本站原发送通知完整正文。
			Method:      http.MethodGet,                // ID通过query传入。
			Description: "api.memberNoticeDetail",      // 独立详情权限名称。
			ApiGroup:    "api.group.notice",            // 沿用通知分组。
			ServiceName: "operator-message-api",        // 当前API服务。
		},
		{
			Path:        "/admin/member-notice/receivers", // 本站原接收会员投递明细。
			Method:      http.MethodPost,                  // 只读JSON分页。
			Description: "api.memberNoticeReceivers",      // 独立明细权限名称。
			ApiGroup:    "api.group.notice",               // 沿用通知分组。
			ServiceName: "operator-message-api",           // 当前API服务。
		},
		{
			Path:        "/admin/member-notice/list", // 本站管理员查询会员通知发送记录。
			Method:      http.MethodPost,             // 只读JSON分页筛选。
			Description: "api.memberNoticeList",      // 独立列表权限名称。
			ApiGroup:    "api.group.notice",          // 复用通知分组。
			ServiceName: "operator-message-api",      // 当前API服务。
		},
	}
}
