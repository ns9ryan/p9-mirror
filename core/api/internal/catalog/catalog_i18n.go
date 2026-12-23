package catalog

import (
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/rpc/coreclient"
)

// 语言数据种子数据
func langSeeds(i18nCode string) []*coreclient.CreateI18NLangReq {
	// 如果i18nCode为运营商，则返回空，等建分站分配语言在迁移
	if i18nCode == i18n.CodeOperator {
		return []*coreclient.CreateI18NLangReq{}
	}

	return []*coreclient.CreateI18NLangReq{
		{Lang: i18n.LangZH, Name: "简体中文", I18NKey: "lang.zh-CN", SortNo: 1},
		{Lang: i18n.LangHK, Name: "繁體中文", I18NKey: "lang.zh-HK", SortNo: 2},
		{Lang: i18n.LangEN, Name: "English", I18NKey: "lang.en-US", SortNo: 3},
	}
}

// 多语言数据种子数据
func i18nSeeds(i18nCode string) []*coreclient.I18NItem {
	items := make([]*coreclient.I18NItem, 0)
	// 如果i18nCode为运营商，则返回空，等建分站分配语言在迁移
	if i18nCode == i18n.CodeOperator {
		// return items
	}
	items = append(items, menuI18n(i18nCode)...)
	items = append(items, apiI18n(i18nCode)...)
	items = append(items, frontI18n(i18nCode)...)
	items = append(items, langI18n(i18nCode)...)
	items = append(items, errorI18n(i18nCode)...)
	items = append(items, levelI18n(i18nCode)...)
	// 如果i18nCode为总网平台，则添加运营商和代理站点的多语言数据
	if i18nCode == i18n.CodePlatform {
		items = append(items, menuI18n(i18n.CodeOperator)...)
		items = append(items, apiI18n(i18n.CodeOperator)...)
		items = append(items, frontI18n(i18n.CodeOperator)...)
		items = append(items, langI18n(i18n.CodeOperator)...)
		items = append(items, errorI18n(i18n.CodeOperator)...)
	}

	return items
}

// 语言多语言数据
func langI18n(i18nCode string) []*coreclient.I18NItem {
	var out []*coreclient.I18NItem
	add := func(key, zh, hk, en string) {
		out = append(out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupLang, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupLang, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupLang, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}
	add("lang.zh-CN", "简体中文", "簡體中文", "Simplified Chinese")
	add("lang.zh-HK", "繁体中文", "繁體中文", "Traditional Chinese")
	add("lang.en-US", "英语", "英語", "English")
	return out
}

// 等级词条数据
func levelI18n(i18nCode string) []*coreclient.I18NItem {
	var out []*coreclient.I18NItem
	add := func(key, zh, hk, en string) {
		out = append(out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupLevel, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupLevel, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupLevel, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}
	add("level.1", "一层", "一層", "Level 1")
	add("level.2", "二层", "二層", "Level 2")
	add("level.3", "三层", "三層", "Level 3")
	add("level.4", "四层", "四層", "Level 4")
	add("level.5", "五层", "五層", "Level 5")
	add("level.6", "六层", "六層", "Level 6")
	add("level.7", "七层", "七層", "Level 7")
	return out
}

// 菜单多语言数据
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
	add("menu.route.system", "系统管理", "系統管理", "System")
	add("menu.route.user", "用户管理", "用戶管理", "Users")
	add("menu.route.role", "角色管理", "角色管理", "Roles")
	add("menu.route.menu", "菜单管理", "菜單管理", "Menus")
	add("menu.route.api", "接口管理", "接口管理", "APIs")
	add("menu.route.i18n", "多语言", "多語言", "I18n")
	add("menu.route.i18nEntry", "词条管理", "詞條管理", "Entries")
	add("menu.route.i18nLang", "语言管理", "語言管理", "Languages")
	add("menu.route.userCreate", "新建用户", "新建用戶", "Create user")
	add("menu.route.userUpdate", "编辑用户", "編輯用戶", "Update user")
	add("menu.route.userDelete", "删除用户", "刪除用戶", "Delete user")
	add("menu.route.userPassword", "重置密码", "重置密碼", "Reset password")
	add("menu.route.userRoles", "绑定角色", "綁定角色", "Bind roles")
	add("menu.route.userIpWhitelist", "IP 白名单", "IP 白名單", "IP whitelist")
	add("menu.route.roleCreate", "新建角色", "新建角色", "Create role")
	add("menu.route.roleUpdate", "编辑角色", "編輯角色", "Update role")
	add("menu.route.roleDelete", "删除角色", "刪除角色", "Delete role")
	add("menu.route.roleMenuAuth", "分配菜单", "分配菜單", "Assign menus")
	add("menu.route.roleApiAuth", "分配接口", "分配接口", "Assign APIs")
	add("menu.route.menuCreate", "新建菜单", "新建菜單", "Create menu")
	add("menu.route.menuUpdate", "编辑菜单", "編輯菜單", "Update menu")
	add("menu.route.menuDelete", "删除菜单", "刪除菜單", "Delete menu")
	add("menu.route.apiCreate", "新建接口", "新建接口", "Create API")
	add("menu.route.apiUpdate", "编辑接口", "編輯接口", "Update API")
	add("menu.route.apiDelete", "删除接口", "刪除接口", "Delete API")
	add("menu.route.i18nCreate", "新建多语言", "新建多語言", "Create i18n")
	add("menu.route.i18nUpdate", "编辑词条", "編輯詞條", "Update i18n")
	add("menu.route.i18nDelete", "删除词条", "刪除詞條", "Delete i18n")
	add("menu.route.i18nExport", "导出词条", "導出詞條", "Export i18n")
	add("menu.route.i18nImport", "导入词条", "導入詞條", "Import i18n")
	add("menu.route.i18nLangCreate", "新建语言", "新建語言", "Create language")
	add("menu.route.i18nLangUpdate", "编辑语言", "編輯語言", "Update language")
	add("menu.route.i18nLangReorder", "调整语言排序", "調整語言排序", "Reorder languages")
	add("menu.route.i18nLangDelete", "删除语言", "刪除語言", "Delete language")
	add("menu.route.log", "日志管理", "日志管理", "Logs")
	add("menu.route.loginLog", "登录日志", "登錄日志", "Login logs")
	add("menu.route.actionLog", "操作日志", "操作日志", "Action logs")
	add("menu.route.errorLog", "错误日志", "錯誤日志", "Error logs")
	add("menu.route.systemAuditLog", "系统日志", "系統日誌", "System logs")
	return out
}

// 接口多语言数据
func apiI18n(i18nCode string) []*coreclient.I18NItem {
	var out []*coreclient.I18NItem
	add := func(key, zh, hk, en string) {
		out = append(out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupAPI, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupAPI, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupAPI, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}
	// 接口组多语言
	add("api.group.user", "用户管理", "用戶管理", "Users")
	add("api.group.role", "角色管理", "角色管理", "Roles")
	add("api.group.menu", "菜单管理", "菜單管理", "Menus")
	add("api.group.api", "接口管理", "接口管理", "APIs")
	add("api.group.authority", "权限管理", "權限管理", "Authority")
	add("api.group.log", "日志管理", "日志管理", "Logs")
	add("api.group.i18n", "多语言", "多語言", "I18n")

	// 接口描述多语言
	add("api.userCreate", "创建后台用户", "創建後台用戶", "Create admin user")
	add("api.userUpdate", "更新后台用户", "更新後台用戶", "Update admin user")
	add("api.userDelete", "删除后台用户", "刪除後台用戶", "Delete admin user")
	add("api.userList", "后台用户列表", "後台用戶列表", "Admin user list")
	add("api.userDetail", "后台用户详情", "後台用戶詳情", "Admin user detail")
	add("api.userPassword", "修改他人密码", "修改他人密碼", "Change another user's password")
	add("api.userRoles", "绑定用户角色", "綁定用戶角色", "Bind user roles")
	add("api.userIpWhitelist", "修改用户IP白名单", "修改用戶IP白名單", "Update user IP whitelist")
	add("api.roleCreate", "创建角色", "創建角色", "Create role")
	add("api.roleUpdate", "更新角色", "更新角色", "Update role")
	add("api.roleDelete", "删除角色", "刪除角色", "Delete role")
	add("api.roleList", "角色列表", "角色列表", "Role list")
	add("api.roleDetail", "角色详情", "角色詳情", "Role detail")
	add("api.menuCreate", "创建菜单", "創建菜單", "Create menu")
	add("api.menuUpdate", "更新菜单", "更新菜單", "Update menu")
	add("api.menuDelete", "删除菜单", "刪除菜單", "Delete menu")
	add("api.menuList", "菜单目录", "菜單目錄", "Menu catalog")
	add("api.apiCreate", "创建API", "創建API", "Create API")
	add("api.apiUpdate", "更新API", "更新API", "Update API")
	add("api.apiDelete", "删除API", "刪除API", "Delete API")
	add("api.apiList", "API目录", "API目錄", "API catalog")
	add("api.authorityMenuUpdate", "分配菜单", "分配菜單", "Assign menus")
	add("api.authorityMenuRole", "查询角色菜单", "查詢角色菜單", "Query role menus")
	add("api.authorityApiUpdate", "分配API", "分配API", "Assign APIs")
	add("api.authorityApiRole", "查询角色API", "查詢角色API", "Query role APIs")
	add("api.authorityMenuAPIs", "预览菜单接口", "預覽菜單接口", "Preview menu APIs")
	add("api.loginLogList", "登录日志列表", "登錄日志列表", "Login log list")
	add("api.actionLogList", "操作日志列表", "操作日志列表", "Action log list")
	add("api.auditEventList", "审计日志列表", "審計日誌列表", "Audit event list")
	add("api.auditEventDetail", "审计日志详情", "審計日誌詳情", "Audit event detail")
	add("api.errorLogList", "错误日志列表", "錯誤日志列表", "Error log list")
	add("api.i18nCreate", "创建多语言", "創建多語言", "Create i18n")
	add("api.i18nUpdate", "更新多语言", "更新多語言", "Update i18n")
	add("api.i18nUpdateByKey", "按词条key更新多语言", "按詞條key更新多語言", "Update i18n by key")
	add("api.i18nDelete", "删除多语言", "刪除多語言", "Delete i18n")
	add("api.i18nDeleteByKey", "按词条key删除多语言", "按詞條key刪除多語言", "Delete i18n by key")
	add("api.i18nList", "多语言列表", "多語言列表", "I18n list")
	add("api.i18nExport", "导出多语言", "導出多語言", "Export i18n")
	add("api.i18nImport", "导入多语言", "導入多語言", "Import i18n")
	add("api.i18nLangCreate", "创建支持的语言", "創建支持的語言", "Create language")
	add("api.i18nLangUpdate", "更新支持的语言", "更新支持的語言", "Update language")
	add("api.i18nLangReorder", "调整语言排序", "調整語言排序", "Reorder languages")
	add("api.i18nLangDelete", "删除支持的语言", "刪除支持的語言", "Delete language")
	add("api.i18nLangList", "支持的语言列表", "支持的語言列表", "Language list")
	return out
}

// 前端多语言数据
func frontI18n(i18nCode string) []*coreclient.I18NItem {
	var out []*coreclient.I18NItem
	add := func(key, zh, hk, en string) {
		out = append(out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupFront, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupFront, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupFront, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}
	addLogin := func(key, zh, hk, en string) {
		out = append(out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupFront, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupFront, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupFront, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}
	add("common.column.operations", "操作", "操作", "Operations")
	add("common.search.reset", "重置", "重置", "Reset")
	add("common.search.search", "搜索", "搜尋", "Search")
	add("common.placeholder.select", "请选择", "請選擇", "Please select")
	add("common.action.delete", "删除", "刪除", "Delete")
	add("common.column.createdAt", "创建时间", "建立時間", "Created At")
	add("common.column.index", "序号", "序號", "No.")
	add("common.okText.save", "保存", "儲存", "Save")
	add("common.message.saveSuccess", "保存成功", "儲存成功", "Saved successfully")
	add("common.action.edit", "编辑", "編輯", "Edit")
	add("common.message.deleteSuccess", "删除成功", "刪除成功", "Deleted successfully")
	add("common.delete.title", "确认删除", "確認刪除", "Confirm Delete")
	add("common.okText.create", "创建", "建立", "Create")
	add("common.message.createSuccess", "创建成功", "建立成功", "Created successfully")
	add("common.column.status", "状态", "狀態", "Status")
	add("common.toolbar.refresh", "刷新", "重新整理", "Refresh")
	add("common.toolbar.add", "添加", "新增", "Add")
	add("common.action.back", "返回", "返回", "Back")
	add("common.status.enabled", "启用", "啟用", "Enabled")
	add("common.message.enabled", "已启用", "已啟用", "Enabled")
	add("common.placeholder.input", "请输入", "請輸入", "Please input")
	add("common.search.statusDisabled", "关闭", "關閉", "Close")
	add("common.all", "全部", "全部", "All")
	add("common.action.view", "查看", "檢視", "View")
	add("common.column.updatedAt", "更新时间", "更新時間", "Updated At")
	add("common.message.submitSuccess", "提交成功", "提交成功", "Submitted successfully")
	add("common.status.disabled", "停用", "停用", "Disabled")
	add("common.delete.okText", "删除", "刪除", "Delete")
	add("common.message.updateSuccess", "更新成功", "更新成功", "Updated successfully")
	add("common.switch.on", "开", "開", "On")
	add("common.switch.off", "关", "關", "Off")
	add("common.yes", "是", "是", "Yes")
	add("common.no", "否", "否", "No")
	addLogin("login.brand.title", "智能科技平台", "智能科技平台", "Intelligent Technology Platform")
	addLogin("login.brand.subtitle", "ZHINENGKEJIPINGTAI", "ZHINENGKEJIPINGTAI", "ZHINENGKEJIPINGTAI")
	addLogin("login.form.title", "用户登录", "用戶登錄", "Sign in")
	addLogin("login.form.userName", "用户名", "用戶名", "Username")
	addLogin("login.form.userName.placeholder", "请输入用户名", "請輸入用戶名", "Enter username")
	addLogin("login.form.userName.errMsg", "请输入用户名", "請輸入用戶名", "Please enter username")
	addLogin("login.form.password", "密码", "密碼", "Password")
	addLogin("login.form.password.placeholder", "请输入密码", "請輸入密碼", "Enter password")
	addLogin("login.form.password.errMsg", "请输入密码", "請輸入密碼", "Please enter password")
	addLogin("login.form.rememberPassword", "记住我", "記住我", "Remember me")
	addLogin("login.form.forgetPassword", "忘记密码?", "忘記密碼?", "Forgot password?")
	addLogin("login.form.login", "登录", "登錄", "Sign in")
	addLogin("login.form.login.success", "登录成功", "登錄成功", "Signed in successfully")
	return out
}

// 错误多语言数据
func errorI18n(i18nCode string) []*coreclient.I18NItem {
	var out []*coreclient.I18NItem
	add := func(key, zh, hk, en string) {
		out = append(out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupError, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupError, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: i18n.GroupError, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}
	add("common.success", "成功", "成功", "Success")
	add("common.unauthorized", "未授权", "未授權", "Unauthorized")
	add("common.forbidden", "无权限", "無權限", "Forbidden")
	add("common.tokenExpired", "登录已过期", "登錄已過期", "Login expired")
	add("common.internal", "内部错误", "內部錯誤", "Internal error")
	add("common.internalError", "内部错误", "內部錯誤", "Internal error")
	add("common.notFound", "资源不存在", "資源不存在", "Resource not found")
	add("common.badRequest", "请求错误", "請求錯誤", "Bad request")
	add("common.timeout", "请求超时", "請求超時", "Request timeout")
	add("common.serviceUnavailable", "服务不可用", "服務不可用", "Service unavailable")
	add("auth.ipMismatch", "登录 IP 已变化，请重新登录", "登錄 IP 已變化，請重新登錄", "Login IP has changed, please login again")
	add("auth.ipNotAllowed", "当前 IP 不在白名单内", "當前 IP 不在白名單內", "Current IP is not in the whitelist")
	add("auth.invalidToken", "登录凭证无效", "登錄憑證無效", "Invalid login credentials")
	add("auth.userSaltMismatch", "用户盐不匹配", "用戶鹽不匹配", "User salt mismatch")
	add("auth.operatorMaintaining", "分站后台正在维护，请稍后登录", "分站後台正在維護，請稍後登入", "The operator console is under maintenance")
	add("auth.userDisabled", "账号已停用", "賬號已停用", "Account disabled")
	add("auth.invalidCredentials", "登录凭证无效", "登錄憑證無效", "Invalid login credentials")
	add("auth.userNotFound", "登录凭证无效，用户不存在", "登錄憑證無效，用戶不存在", "Invalid login credentials, user not found")
	return out
}
