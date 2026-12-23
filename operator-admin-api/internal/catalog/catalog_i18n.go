package catalog

import (
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/rpc/coreclient"
)

// 多语言种子数据
func langSeeds(i18nCode string) []*coreclient.CreateI18NLangReq {
	// 分站语言由建站分配迁移，此处不注册
	return []*coreclient.CreateI18NLangReq{}
}

// 多语言词典种子数据
func i18nSeeds(i18nCode string) []*coreclient.I18NItem {
	items := make([]*coreclient.I18NItem, 0)
	items = append(items, menuI18n(i18nCode)...)
	items = append(items, apiI18n(i18nCode)...)
	items = append(items, frontI18n(i18nCode)...)
	items = append(items, errorI18n(i18nCode)...)
	items = append(items, baseDataI18n(i18nCode)...)
	return items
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
	add("menu.route.system", "系统管理", "系統管理", "System")
	add("menu.route.siteConfig", "站点设置", "站點設置", "Site settings")
	add("menu.route.memberAuditLog", "会员日志", "會員日誌", "Member logs")
	add("menu.route.agentAuditLog", "代理日志", "代理日誌", "Agent logs")
	add("menu.route.agent", "代理管理", "代理管理", "Agents")
	add("menu.route.agentList", "代理列表", "代理列表", "Agent list")
	add("menu.route.agentTree", "代理树", "代理樹", "Agent tree")
	add("menu.route.agentConfig", "代理配置", "代理配置", "Agent config")
	add("menu.route.agentLevel", "代理等级", "代理等級", "Agent levels")
	add("menu.route.agentCreate", "添加代理", "添加代理", "Create agent")
	add("menu.route.agentSearch", "搜索代理", "搜索代理", "Search agents")
	add("menu.route.agentConfigUpdate", "更新代理配置", "更新代理配置", "Update agent config")
	add("menu.route.agentLevelUpdate", "更新代理等级", "更新代理等級", "Update agent levels")
	add("menu.route.agentApply", "代理申请", "代理申請", "Agent applies")
	add("menu.route.agentApplyReview", "审批代理申请", "審批代理申請", "Review agent apply")
	add("menu.route.agentApplyAdd", "添加代理申请", "添加代理申請", "Add agent apply")
	add("menu.route.agentProfileGet", "查看代理资料", "查看代理資料", "Get agent profile")
	add("menu.route.agentPasswordReset", "重置登录密码", "重置登錄密碼", "Reset login password")
	add("menu.route.agentWithdrawPasswordReset", "重置提现密码", "重置提現密碼", "Reset withdraw password")
	add("menu.route.agentShareRateUpdate", "修改占成", "修改佔成", "Update share rate")
	add("menu.route.agentPayoutUpdate", "修改出款限制", "修改出款限制", "Update payout restriction")
	add("menu.route.agentStatusUpdate", "修改代理状态", "修改代理狀態", "Update agent status")
	add("menu.route.agentRemarkUpdate", "修改代理备注", "修改代理備註", "Update agent remark")
	add("menu.route.agentProfileUpdate", "修改代理资料", "修改代理資料", "Update agent profile")
	add("menu.route.agentOpLogs", "资料变更记录", "資料變更記錄", "Profile change logs")
	add("menu.route.agentLoginLog", "代理日志", "代理日誌", "Agent login logs")
	add("menu.route.agentLoginAssociation", "关联检索", "關聯檢索", "Login associations")
	add("menu.route.agentDepositOrder", "人工存款", "人工存款", "Agent deposit orders")
	add("menu.route.agentDepositOrderAudit", "存款订单审核", "存款訂單審核", "Deposit Order Audit")
	add("menu.route.agentDepositOrderManage", "存款订单管理", "存款訂單管理", "Deposit Order Management")
	add("menu.route.agentTurnover", "流水管理", "流水管理", "Turnover")
	add("menu.route.agentDepositOrderAdd", "添加人工存款", "添加人工存款", "Add deposit order")
	add("menu.route.agentDepositOrderList", "人工存款订单列表", "人工存款訂單列表", "Deposit order list")
	add("menu.route.agentTurnoverAdd", "添加流水", "添加流水", "Add turnover")
	add("menu.route.agentTurnoverList", "流水列表", "流水列表", "Turnover list")

	// 会员管理
	add("menu.memberManage", "会员管理", "會員管理", "Member management")
	add("menu.memberManage.list", "会员列表", "會員列表", "Member list")
	add("menu.route.memberLevel", "层级管理", "層級管理", "Member levels")
	add("menu.route.memberVip", "VIP管理", "VIP管理", "VIP management")
	add("menu.route.memberContactBindingCodeList", "验证码记录", "驗證碼記錄", "Contact binding code records")

	// 层级管理操作权限
	add("menu.route.memberAutoLevelCreate", "创建自动层级", "建立自動層級", "Create auto level")
	add("menu.route.memberFixedLevelCreate", "创建固定层级", "建立固定層級", "Create fixed level")
	add("menu.route.memberFixedLevelUpdate", "修改固定层级", "修改固定層級", "Update fixed level")
	add("menu.route.memberFixedLevelDelete", "删除固定层级", "刪除固定層級", "Delete fixed level")
	add("menu.route.memberSearchByCode", "搜索会员", "搜索會員", "Search members")

	// 会员列表操作权限
	add("menu.route.memberCreate", "创建会员", "建立會員", "Create member")
	add("menu.route.memberBatchCreate", "批量创建会员", "批次建立會員", "Create members in batch")
	add("menu.route.memberExport", "导出会员", "匯出會員", "Export members")
	add("menu.route.memberStatusUpdate", "修改会员状态", "修改會員狀態", "Update member status")
	add("menu.route.memberPasswordReset", "重置会员登录密码", "重置會員登入密碼", "Reset member login password")
	add("menu.route.memberAuthErrorsReset", "重置认证错误次数", "重置認證錯誤次數", "Reset auth error counts")
	add("menu.route.memberContactUpdate", "修改会员联系方式", "修改會員聯繫方式", "Update member contact")
	add("menu.route.memberContactCodeSend", "发送联系方式验证码", "發送聯繫方式驗證碼", "Send contact binding code")
	add("menu.route.memberRemarkUpdate", "修改会员备注", "修改會員備註", "Update member remark")
	add("menu.route.memberChatUpdate", "修改禁言开关", "修改禁言開關", "Update chat ban")
	add("menu.route.memberBettingUpdate", "修改禁止投注开关", "修改禁止投注開關", "Update betting ban")
	add("menu.route.memberWithdrawalUpdate", "修改禁止提款开关", "修改禁止提款開關", "Update withdrawal ban")
	add("menu.route.memberLevelAutoUpdate", "修改会员自动层级", "修改會員自動層級", "Update member auto level")
	add("menu.route.memberLevelFixedUpdate", "修改会员固定层级", "修改會員固定層級", "Update member fixed levels")

	// VIP 管理操作权限
	add("menu.route.memberVipConfigUpdate", "修改VIP基础配置", "修改VIP基礎配置", "Update VIP base config")
	add("menu.route.memberVipLevelCreate", "创建VIP等级", "建立VIP等級", "Create VIP level")
	add("menu.route.memberVipLevelUpdate", "修改VIP等级", "修改VIP等級", "Update VIP level")
	add("menu.route.memberVipLevelDelete", "删除VIP等级", "刪除VIP等級", "Delete VIP level")
	add("menu.route.memberVipIconUpdate", "修改VIP图标", "修改VIP圖標", "Update VIP icon")
	add("menu.route.memberVipIconReset", "恢复默认VIP图标", "恢復預設VIP圖標", "Reset VIP icon")

	// 站点设置操作权限
	add("menu.route.siteSettingsSave", "保存站点设置", "儲存站點設置", "Save site settings")
	add("menu.route.siteRegionsUpdate", "修改经营地区", "修改經營地區", "Update operating regions")
	add("menu.route.siteLanguagesUpdate", "修改开放语言", "修改開放語言", "Update site languages")

	// 财务中心
	add("menu.route.financeCenter", "财务中心", "財務中心", "Finance")
	add("menu.route.financeDepositAudit", "存款审核", "存款審核", "Deposit audit")
	add("menu.route.financeDepositManage", "存款管理", "存款管理", "Deposit manage")
	add("menu.route.financeMemberWalletLedger", "会员资金流水", "會員資金流水", "Member wallet ledger")
	add("menu.route.financeDepositOrderManage", "下载报表", "下載報表", "Export report")
	add("menu.route.financeMemberDepositAudit", "会员存款审核", "會員存款審核", "Member deposit audit")
	add("menu.route.financeSimulatedTurnover", "模拟流水", "模擬流水", "Simulated turnover")
	add("menu.route.financeMemberDepositAuditList", "会员存款审核列表", "會員存款審核列表", "Member deposit audit list")
	add("menu.route.financeSimulatedTurnoverList", "模拟流水列表", "模擬流水列表", "Simulated turnover list")
	add("menu.route.FinanceDepositOrderClaim", "领取审核", "領取審核", "Claim order")
	add("menu.route.FinanceDepositOrderRelease", "释放审核", "釋放審核", "Release order")
	add("menu.route.FinanceDepositOrderApprove", "审核通过", "審核通過", "Approve order")
	add("menu.route.FinanceDepositOrderReject", "审核拒绝", "審核拒絕", "Reject order")
	add("menu.route.FinanceDepositOrderFreeze", "冻结订单", "凍結訂單", "Freeze order")
	add("menu.route.FinanceDepositOrderUnfreeze", "解冻订单", "解凍訂單", "Unfreeze order")
	add("menu.route.financeDepositOrderAdd", "添加人工存款", "添加人工存款", "Add deposit order")
	add("menu.route.financeTurnoverAdd", "添加流水", "添加流水", "Add turnover")

	// 优惠中心
	add("menu.route.promoCenter", "优惠中心", "優惠中心", "Promotions")
	add("menu.route.activityCenter", "活动中心", "活動中心", "Activity Center")
	add("menu.route.taskCenter", "任务中心", "任務中心", "Task Center")
	add("menu.route.activityCheckin", "签到活动", "簽到活動", "Check-In Activity")
	add("menu.route.activityCheckinRecordList", "签到记录", "簽到記錄", "Check-in Records")

	// 活动中心操作权限
	add("menu.route.activityCreate", "创建活动", "建立活動", "Create activity")
	add("menu.route.activityUpdate", "编辑活动", "編輯活動", "Update activity")
	add("menu.route.activityAutoAuditUpdate", "修改自动审核配置", "修改自動審核配置", "Update auto audit")
	add("menu.route.activityClose", "关闭活动", "關閉活動", "Close activity")
	add("menu.route.activityPublish", "发布活动", "發佈活動", "Publish activity")
	add("menu.route.activityParticipate", "手动参与活动", "手動參與活動", "Participate in activity")
	add("menu.route.activityOrderAuditList", "活动订单审核列表", "活動訂單審核列表", "Activity order audit list")
	add("menu.route.activityOrderAudit", "审核活动订单", "審核活動訂單", "Audit activity order")
	add("menu.route.activityOrderClaim", "领取活动奖励", "領取活動獎勵", "Claim activity reward")
	add("menu.route.activityCheckinAction", "代会员签到", "代會員簽到", "Check-in for member")

	// 任务中心操作权限
	add("menu.route.taskConfigUpdate", "修改任务配置", "修改任務配置", "Update task config")
	add("menu.route.taskRewardUpdateStatus", "更新任务奖励状态", "更新任務獎勵狀態", "Update task reward status")
	add("menu.route.taskGlobalConfigUpdate", "更新全局任务配置", "更新全局任務配置", "Update global task config")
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
	add("api.memberExport", "导出会员 CSV", "匯出會員 CSV", "Export members CSV")
	// 初始化 API
	add("api.initStatus", "初始化状态检测", "初始化狀態檢測", "Init status check")

	// 网站管理 API
	add("api.group.operatorSite", "网站管理", "網站管理", "Website management")
	add("api.operatorSiteInfo", "查看网站配置", "查看網站配置", "View website configuration")
	add("api.operatorSiteSettingsSave", "保存网站配置", "儲存網站配置", "Save website configuration")
	add("api.operatorSiteRegionsUpdate", "修改经营地区", "修改經營地區", "Update operating regions")
	add("api.operatorSiteLanguagesUpdate", "修改开放语言", "修改開放語言", "Update website languages")

	// 代理管理 API
	add("api.group.agent", "代理管理", "代理管理", "Agents")

	// 会员管理 API
	add("api.group.member", "会员管理", "會員管理", "Members")

	// 会员管理 API
	add("api.memberList", "会员列表", "會員列表", "Member list")
	add("api.memberAutoLevelUpdate", "修改会员自动层级", "修改會員自動層級", "Update member auto level")
	add("api.memberFixedLevelsUpdate", "修改会员固定层级", "修改會員固定層級", "Update member fixed levels")
	add("api.memberUpdateStatus", "修改会员状态", "修改会员状态", "UpdateStatus")
	add("api.memberResetLoginPassword", "重置会员登录密码", "重置會員登入密碼", "Reset member login password")
	add("api.memberResetAuthErrors", "重置会员认证错误次数", "重置会员认证错误次数", "ResetAuthErrors")
	add("api.memberContactBindingCodeList", "查询会员联系方式绑定验证码记录", "查詢會員聯繫方式綁定驗證碼記錄", "List member contact binding codes")
	add("api.memberContactBindingCodeSend", "发送会员联系方式验证码", "發送會員聯繫方式驗證碼", "Send member contact binding code")
	add("member.contactBindingCodeInvalid", "验证码无效或已过期", "驗證碼無效或已過期", "Invalid or expired verification code")
	add("member.contactBindingCodeTooFrequent", "验证码请求过于频繁", "驗證碼請求過於頻繁", "Verification code requested too frequently")
	add("member.contactBindingCodeSendFailed", "验证码发送失败", "驗證碼發送失敗", "Could not send verification code")
	add("member.emailAlreadyBound", "该邮箱已被其他会员绑定，请更换邮箱", "該郵箱已被其他會員綁定，請更換郵箱", "This email is already bound to another member. Use a different email.")
	add("member.phoneAlreadyBound", "该手机号已被其他会员绑定，请更换手机号", "該手機號已被其他會員綁定，請更換手機號", "This phone number is already bound to another member. Use a different phone number.")
	add("api.memberUpdateContact", "修改会员联系方式", "修改會員聯繫方式", "Update member contact")
	add("api.memberListImages", "获取会员头像资源", "取得會員頭像資源", "List member image resources")
	add("api.memberUpdateRemark", "修改会员备注", "修改会员备注", "UpdateRemark")
	add("api.memberUpdateChat", "修改会员禁言开关", "修改会员禁言开关", "UpdateChat")
	add("api.memberUpdateBetting", "修改会员禁止投注开关", "修改会员禁止投注开关", "UpdateBetting")
	add("api.memberUpdateWithdrawal", "修改会员禁止提款开关", "修改会员禁止提款开关", "UpdateWithdrawal")
	add("api.memberCreate", "创建会员", "建立會員", "Create member")
	add("api.memberBatchCreate", "批量创建会员", "批次建立會員", "Create members in batch")
	add("api.memberDetail", "会员详情", "會員詳情", "Member detail")
	add("api.memberSearchByCode", "按编号/账号/昵称搜索会员", "按編號/帳號/暱稱搜索會員", "Search members by code/account/nickname")

	// 会员钱包 API
	add("api.memberWalletLedgerList", "会员钱包资金流水列表", "會員錢包資金流水列表", "Member wallet ledger list")

	// 会员自动层级 API
	add("api.memberAutoLevelList", "自动层级列表", "自動層級列表", "Auto level list")
	add("api.memberAutoLevelCreate", "创建自动层级", "建立自動層級", "Create auto level")

	// 会员固定层级 API
	add("api.memberFixedLevelList", "固定层级列表", "固定層級列表", "Fixed level list")
	add("api.memberFixedLevelCreate", "创建固定层级", "建立固定層級", "Create fixed level")
	add("api.memberFixedLevelUpdate", "修改固定层级", "修改固定層級", "Update fixed level")
	add("api.memberFixedLevelDelete", "删除固定层级", "刪除固定層級", "Delete fixed level")

	// VIP 基础配置 API
	add("api.memberVipConfigGet", "获取VIP基础配置", "獲取VIP基礎配置", "Get VIP base config")
	add("api.memberVipConfigUpdate", "修改VIP基础配置", "修改VIP基礎配置", "Update VIP base config")

	// VIP 等级 API
	add("api.memberVipLevelList", "VIP等级列表", "VIP等級列表", "VIP level list")
	add("api.memberVipLevelGet", "获取VIP等级详情", "獲取VIP等級詳情", "Get VIP level detail")
	add("api.memberVipLevelCreate", "创建VIP等级", "建立VIP等級", "Create VIP level")
	add("api.memberVipLevelUpdate", "修改VIP等级", "修改VIP等級", "Update VIP level")
	add("api.memberVipLevelDelete", "删除VIP等级", "刪除VIP等級", "Delete VIP level")

	// VIP 图标 API
	add("api.memberVipIconList", "VIP图标组列表", "VIP圖標組列表", "VIP icon group list")
	add("api.memberVipIconUpdate", "修改VIP图标", "修改VIP圖標", "Update VIP icon")
	add("api.memberVipIconReset", "恢复默认VIP图标", "恢復預設VIP圖標", "Reset VIP icon")

	// 活动管理 API
	add("api.group.activity", "活动管理", "活動管理", "Activities")
	add("api.activityCreate", "创建活动", "建立活動", "Create activity")
	add("api.activityUpdate", "编辑活动", "編輯活動", "Update activity")
	add("api.activityUpdateAutoAudit", "修改活动自动审核配置", "修改活動自動審核配置", "Update activity auto audit")
	add("api.activityDetail", "活动详情", "活動詳情", "Activity detail")
	add("api.activityList", "活动列表", "活動列表", "Activity list")
	add("api.activityStatsList", "活动统计列表", "活動統計列表", "Activity stats list")
	add("api.activityClose", "关闭活动", "關閉活動", "Close activity")
	add("api.activityPublish", "发布活动", "發佈活動", "Publish activity")
	add("api.activityEnumParams", "活动枚举参数", "活動枚舉參數", "Activity enum params")
	add("api.activityParticipate", "手动参与活动", "手動參與活動", "Participate in activity")
	add("api.group.activityOrder", "活动订单", "活動訂單", "Activity orders")
	add("api.activityOrderList", "活动订单列表", "活動訂單列表", "Activity order list")
	add("api.activityOrderAuditList", "活动订单审核列表", "活動訂單審核列表", "Activity order audit list")
	add("api.activityOrderAudit", "活动订单审核", "活動訂單審核", "Audit activity order")
	add("api.activityOrderClaim", "领取活动奖励", "領取活動獎勵", "Claim activity reward")
	add("api.activityOrderDetail", "活动订单详情", "活動訂單詳情", "Activity order detail")
	add("api.group.activityCheckin", "签到活动", "簽到活動", "Check-in Activity")
	add("api.activityCheckinRecords", "签到记录", "簽到記錄", "Check-in Records")
	add("api.activityCheckin", "代会员签到", "代會員簽到", "Check-in for member")
	add("activity.checkinAlreadyDone", "今日已签到", "今日已簽到", "Already checked in today")
	add("activity.checkinCycleEnd", "签到周期已结束", "簽到週期已結束", "Check-in cycle has ended")
	add("activity.checkinConditionNotMet", "签到条件未满足", "簽到條件未滿足", "Check-in conditions not met")

	// 任务管理 API
	add("api.group.task", "任务中心", "任務中心", "Task Center")
	add("api.taskConfigList", "任务配置列表", "任務配置列表", "Task config list")
	add("api.taskConfigUpdate", "修改任务配置", "修改任務配置", "Update task config")
	add("api.taskRewardList", "会员任务奖励订单查询", "會員任務獎勵訂單查詢", "Member task reward list")

	add("api.agentList", "代理列表", "代理列表", "Agent list")
	add("api.agentCreate", "分站添加代理", "分站添加代理", "Add operator agent")
	add("api.agentSearch", "搜索代理", "搜索代理", "Search agents")
	add("api.agentOperatorList", "分站代理分组列表", "分站代理分組列表", "Operator agent groups")
	add("api.agentLevelList", "代理等级列表", "代理等級列表", "Agent level list")
	add("api.agentLevelUpdate", "批量更新代理等级", "批量更新代理等級", "Update agent levels")
	add("resource", "图片素材", "圖片素材", "Image resources")
	add("api.resourceUpload", "上传图片素材", "上傳圖片素材", "Upload image resource")

	add("api.agentConfigGet", "获取代理配置", "獲取代理配置", "Get agent config")
	add("api.agentConfigUpdate", "更新代理配置", "更新代理配置", "Update agent config")
	add("api.agentLineDefaults", "代理线默认代理", "代理線默認代理", "Default agents by line")
	add("api.agentTreeNode", "代理树节点", "代理樹節點", "Agent tree node")
	add("api.agentTreeAncestors", "代理上级链", "代理上級鏈", "Agent ancestor chain")
	add("api.agentApplyList", "代理申请列表", "代理申請列表", "Agent apply list")
	add("api.agentApplyReview", "审批代理申请", "審批代理申請", "Review agent apply")
	add("api.agentProfileGet", "获取代理资料", "獲取代理資料", "Get agent profile")
	add("api.agentPasswordReset", "重置登录密码", "重置登錄密碼", "Reset login password")
	add("api.agentWithdrawPasswordReset", "重置提现密码", "重置提現密碼", "Reset withdraw password")
	add("api.agentShareRateUpdate", "修改占成", "修改佔成", "Update share rate")
	add("api.agentPayoutUpdate", "修改出款限制", "修改出款限制", "Update payout restriction")
	add("api.agentStatusUpdate", "修改代理状态", "修改代理狀態", "Update agent status")
	add("api.agentRemarkUpdate", "修改代理备注", "修改代理備註", "Update agent remark")
	add("api.agentProfileUpdate", "修改代理资料", "修改代理資料", "Update agent profile")
	add("api.agentOpLogs", "代理资料变更操作日志", "代理資料變更操作日誌", "Agent profile op logs")
	add("api.agentLoginLogList", "代理登录日志列表", "代理登錄日誌列表", "Agent login log list")
	add("api.agentLoginAssociations", "关联检索登录日志", "關聯檢索登錄日誌", "Login association search")
	// 财务管理 API
	add("api.group.finance", "财务管理", "財務管理", "Finance")

	add("api.agentDepositOrderAdd", "添加人工存款订单", "添加人工存款訂單", "Add agent deposit order")
	add("api.agentDepositOrderList", "人工存款订单列表", "人工存款訂單列表", "Agent deposit order list")
	add("api.agentDepositOrderClaim", "领取审核", "領取審核", "Claim Review")
	add("api.agentDepositOrderRelease", "释放审核", "釋放審核", "Release Review")
	add("api.agentDepositOrderApprove", "审核通过", "審核通過", "Approve")
	add("api.agentDepositOrderReject", "审核拒绝", "審核拒絕", "Reject")
	add("api.agentDepositOrderFreeze", "冻结", "凍結", "Freeze")
	add("api.agentDepositOrderUnfreeze", "解冻", "解凍", "Unfreeze")
	add("api.exportAgentDepositOrders", "导出存款订单", "匯出存款訂單", "Export Deposit Orders")
	add("api.agentTurnoverAdd", "添加流水", "添加流水", "Add turnover")
	add("api.agentTurnoverList", "流水列表", "流水列表", "Turnover list")

	add("api.taskConfigList", "任务配置列表", "任務配置列表", "Task config list")
	add("api.taskConfigUpdate", "更新任务配置", "更新任務配置", "Update task config")
	add("api.taskRewardList", "任务奖励列表", "任務獎勵列表", "Task reward list")
	add("api.taskRewardUpdateStatus", "更新任务奖励状态", "更新任務獎勵狀態", "Update task reward status")
	add("api.taskGlobalConfigList", "全局任务配置列表", "全局任務配置列表", "Global task config list")
	add("api.taskGlobalConfigUpdate", "更新全局任务配置", "更新全局任務配置", "Update global task config")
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
	add("agent.loginType.1", "登录", "登錄", "Login")
	add("agent.loginType.2", "注册", "註冊", "Register")
	add("agent.deviceType.1", "PC网页", "PC網頁", "PC Web")
	add("agent.deviceType.2", "H5", "H5", "H5")
	add("agent.deviceType.3", "Android", "Android", "Android")
	add("agent.deviceType.4", "iOS", "iOS", "iOS")
	add("agent.deviceType.5", "PC客户端", "PC客戶端", "PC Client")
	add("agent.loginResult.1", "成功", "成功", "Success")
	add("agent.loginResult.2", "密码无效", "密碼無效", "Invalid password")
	add("agent.loginResult.3", "账号停用", "帳號停用", "Account disabled")
	add("agent.loginResult.4", "账号不存在", "帳號不存在", "Account not found")
	add("agent.opResult.1", "成功", "成功", "Success")
	add("agent.opResult.2", "失败", "失敗", "Failed")
	add("agent.opTargetType.1", "代理账号", "代理帳號", "Agent account")
	add("agent.opTargetType.2", "会员账号", "會員帳號", "Member account")
	add("agent.adminType.1", "分站管理员", "分站管理員", "Operator admin")
	add("agent.adminType.2", "分站代理", "分站代理", "Operator agent")
	add("agent.opAction.create", "创建代理", "創建代理", "Create agent")
	add("agent.opAction.delete", "删除代理", "刪除代理", "Delete agent")
	add("agent.opAction.share_rate", "更新占成", "更新佔成", "Update share rate")
	add("agent.opAction.payout_restricted", "更新出款限制", "更新出款限制", "Update payout restriction")
	add("agent.opAction.status", "更新状态", "更新狀態", "Update status")
	add("agent.opAction.remark", "更新备注", "更新備註", "Update remark")
	add("agent.opAction.reset_login_password", "重置登录密码", "重置登錄密碼", "Reset login password")
	add("agent.opAction.update_login_password", "修改登录密码", "修改登錄密碼", "Update login password")
	add("agent.opAction.update_withdraw_password", "修改提款密码", "修改提款密碼", "Update withdraw password")
	add("agent.opAction.profile", "更新资料", "更新資料", "Update profile")
	add("agent.opAction.profile.avatar", "更新头像", "更新頭像", "Update avatar")
	add("agent.opAction.profile.realname", "更新真实姓名", "更新真實姓名", "Update real name")
	add("agent.opAction.profile.telegram", "更新 Telegram", "更新 Telegram", "Update Telegram")
	add("agent.opAction.profile.facebook", "更新 Facebook", "更新 Facebook", "Update Facebook")
	add("agent.opAction.profile.whatsapp", "更新 WhatsApp", "更新 WhatsApp", "Update WhatsApp")
	add("agent.opAction.profile.mobile", "更新手机号", "更新手機號", "Update mobile")
	add("agent.opAction.profile.nickname", "更新昵称", "更新暱稱", "Update nickname")
	add("agent.opAction.profile.id_document", "更新证件号", "更新證件號", "Update ID document")
	add("agent.opAction.profile.zalo", "更新 Zalo", "更新 Zalo", "Update Zalo")
	add("agent.opAction.profile.twitter", "更新 Twitter", "更新 Twitter", "Update Twitter")
	add("agent.opAction.profile.line", "更新 Line", "更新 Line", "Update Line")
	add("agent.opAction.profile.email", "更新邮箱", "更新郵箱", "Update email")

	// 活动枚举
	add("activity.type.1", "充值", "充值", "Recharge")
	add("activity.type.2", "洗码", "洗碼", "Wagering")
	add("activity.type.3", "推荐会员", "推薦會員", "Recommended Member")
	add("activity.type.4", "幸运转盘", "幸運轉盤", "Lucky Wheel")
	add("activity.type.5", "助力", "助力", "Assist")
	add("activity.type.6", "盲盒", "盲盒", "Blind Box")
	add("activity.type.7", "新人彩金", "新人彩金", "Newcomer Bonus")
	add("activity.type.8", "全民代理", "全民代理", "Universal Agent")
	add("activity.type.9", "救援金", "救援金", "Rescue Fund")
	add("activity.type.10", "幸运注单", "幸運注單", "Lucky Bet")
	add("activity.type.11", "VIP奖金", "VIP獎金", "VIP Reward")
	add("activity.type.12", "红包雨", "紅包雨", "Red Envelope Rain")
	add("activity.type.13", "图文(广告)", "圖文(廣告)", "Image/Text Ad")
	add("activity.type.14", "签到", "簽到", "Attendance")
	add("activity.status.1", "草稿", "草稿", "Draft")
	add("activity.status.2", "进行中", "進行中", "Ongoing")
	add("activity.status.3", "已结束", "已結束", "Closed")
	add("activity.applyMode.1", "自动参与", "自動參與", "Auto apply")
	add("activity.applyMode.2", "手动参与", "手動參與", "Manual apply")
	add("activity.section.1", "大厅", "大廳", "Lobby")
	add("activity.section.2", "电子", "電子", "Electronic")
	add("activity.section.3", "体育", "體育", "Sports")
	add("activity.cycleMode.1", "不循环", "不循環", "No cycle")
	add("activity.cycleMode.2", "每日循环", "每日循環", "Daily")
	add("activity.cycleMode.3", "每周循环", "每週循環", "Weekly")
	add("activity.cycleMode.4", "每月循环", "每月循環", "Monthly")
	add("activity.cycleMode.5", "无限循环", "無限循環", "Infinite")
	add("activity.payoutMode.1", "手动领取(过期作废)", "手動領取(過期作廢)", "Manual claim(expire void)")
	add("activity.payoutMode.2", "手动领取(过期自动领取)", "手動領取(過期自動領取)", "Manual claim(expire auto)")
	add("activity.payoutMode.3", "自动派发", "自動派發", "Auto payout")
	add("activity.payoutTiming.1", "实时(影响留存)", "實時(影響留存)", "Realtime(affect retention)")
	add("activity.payoutTiming.2", "次日(财务过账后)", "次日(財務過賬後)", "Next day(after financial posting)")
	add("activity.bonusMode.1", "固定金额多档", "固定金額多檔", "Fixed multi-tier")
	add("activity.bonusMode.2", "按比例多档", "按比例多檔", "Percentage multi-tier")
	add("activity.bonusMode.3", "固定金额阶梯最高下发", "固定金額階梯最高下發", "Fixed tiered highest")
	add("activity.bonusMode.4", "按比例阶梯最高下发", "按比例階梯最高下發", "Percentage tiered highest")
	add("activity.bonusMode.5", "单独奖励", "單獨獎勵", "Separate reward")
	add("activity.betClaimMode.1", "逐条领取", "逐條領取", "Claim by item")
	add("activity.betClaimMode.2", "最高档领取", "最高檔領取", "Claim highest")
	add("activity.betClaimMode.3", "累计领取", "累計領取", "Claim cumulative")
	add("activity.depositRewardType.1", "首充", "首充", "First deposit")
	add("activity.depositRewardType.2", "次存", "次存", "Second deposit")
	add("activity.depositRewardType.3", "日累计", "日累計", "Daily cumulative")
	add("activity.depositRewardType.4", "单笔", "單筆", "Single")
	add("activity.wheelTriggerMode.1", "仅投注", "僅投注", "Bet only")
	add("activity.wheelTriggerMode.2", "仅充值", "僅充值", "Deposit only")
	add("activity.wheelTriggerMode.3", "投注或充值", "投注或充值", "Bet or deposit")
	add("activity.wageringBase.1", "本金+赠送", "本金+贈送", "Principal + bonus")
	add("activity.wageringBase.2", "仅赠送", "僅贈送", "Bonus only")
	add("activity.clientType.1", "PC网页", "PC網頁", "PC Web")
	add("activity.clientType.2", "移动网页", "移動網頁", "Mobile Web")
	add("activity.clientType.3", "安卓APP", "安卓APP", "Android App")
	add("activity.clientType.4", "iOS APP", "iOS APP", "iOS App")
	add("activity.applyLimitType.1", "同设备号限参与一次", "同設備號限參與一次", "Same device udid once")
	add("activity.applyLimitType.2", "同设备IP限参与一次", "同設備IP限參與一次", "Same device IP once")
	add("activity.claimLimitType.1", "完成充值才能领取", "完成充值才能領取", "Require deposit")
	add("activity.claimLimitType.2", "完成银行卡绑定才能领取", "完成銀行卡綁定才能領取", "Require bank binding")
	add("activity.claimLimitType.3", "完成短信验证才能领取", "完成短信驗證才能領取", "Require SMS verification")
	add("activity.claimLimitType.4", "完成邮箱验证才能领取", "完成郵箱驗證才能領取", "Require email verification")
	add("activity.claimLimitType.5", "完成姓名填写才能领取", "完成姓名填寫才能領取", "Require real name")
	add("activity.claimType.1", "用户手动领取", "用戶手動領取", "Manual claim")
	add("activity.claimType.2", "系统自动领取", "系統自動領取", "Auto claim")
	add("activity.claimType.3", "管理员手动领取", "管理員手動領取", "Admin claim")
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
	add("resource.invalidFile",
		"图片格式、尺寸或大小不符合场景要求", "圖片格式、尺寸或大小不符合場景要求",
		"Image does not meet the scene requirements")
	add("resource.uploadFailed", "图片上传失败", "圖片上傳失敗", "Image upload failed")
	add("common.invalidParam", "参数无效", "參數無效", "Invalid parameter")
	add("common.invalidPhone", "手机号无效", "手機號無效", "Invalid phone number")
	add("auth.ipMismatch", "登录 IP 已变化，请重新登录", "登錄 IP 已變化，請重新登錄", "Login IP has changed, please login again")
	add("auth.ipNotAllowed", "当前 IP 不在白名单内", "當前 IP 不在白名單內", "Current IP is not in the whitelist")
	add("auth.invalidToken", "登录凭证无效", "登錄憑證無效", "Invalid login credentials")
	add("auth.userSaltMismatch", "用户盐不匹配", "用戶鹽不匹配", "User salt mismatch")
	add("auth.userDisabled", "账号已停用", "賬號已停用", "Account disabled")
	add("auth.invalidCredentials", "登录凭证无效", "登錄憑證無效", "Invalid login credentials")
	add("auth.userNotFound", "登录凭证无效，用户不存在", "登錄憑證無效，用戶不存在", "Invalid login credentials, user not found")
	add("auth.passwordIncorrect", "密码错误", "密碼錯誤", "Incorrect password")
	add("auth.accountOrPasswordIncorrect", "账号或密码错误", "賬號或密碼錯誤", "Incorrect account or password")
	add("auth.usernamePasswordRequired", "用户名和密码不能为空", "用戶名和密碼不能為空", "Username and password required")
	add("auth.operatorCodeRequired", "分站编码不能为空", "分站編碼不能為空", "Operator code required")
	add("auth.refreshTokenRequired", "刷新令牌不能为空", "刷新令牌不能為空", "Refresh token required")
	add("agent.levelItemsRequired", "等级项不能为空", "等級項不能為空", "Level items required")
	add("agent.levelDuplicate", "等级重复", "等級重複", "Duplicate level")
	add("agent.levelOutOfRange", "等级超出范围", "等級超出範圍", "Level out of range")
	add("agent.shareRateInvalid", "占成比例无效", "佔成比例無效", "Invalid share rate")
	add("agent.shareRateOrderInvalid", "占成比例区间无效", "佔成比例區間無效", "Invalid share rate range")
	add("agent.configMissing", "代理配置不存在", "代理配置不存在", "Agent config missing")
	add("agent.designatedAgentMissing", "指定代理不存在", "指定代理不存在", "Designated agent missing")
	add("agent.designatedAgentInvalid", "指定代理无效", "指定代理無效", "Designated agent invalid")
	add("agent.parentNotFound", "上级代理不存在", "上級代理不存在", "Parent agent not found")
	add("agent.parentLevelInvalid", "上级代理层级无效", "上級代理層級無效", "Parent agent level invalid")
	add("agent.parentDisabled", "上级代理已停用", "上級代理已停用", "Parent agent disabled")
	add("agent.parentRequired", "必须指定上级代理", "必須指定上級代理", "Parent agent required")
	add("agent.levelExceeded", "代理层级超限，无法再添加下级", "代理層級超限，無法再添加下級", "Agent level exceeded, cannot add sub-agent")
	add("agent.shareRateExceedParent", "占成不能超过上级", "佔成不能超過上級", "Share rate exceeds parent")
	add("agent.shareRateExceedMax", "占成不能超过上限", "佔成不能超過上限", "Share rate exceeds max")
	add("agent.shareRateBelowChild", "占成不能低于下级", "佔成不能低於下級", "Share rate below child")
	add("agent.fieldsRequired", "代理字段不能为空", "代理字段不能為空", "Agent fields required")
	add("agent.conflict", "代理账号已存在", "代理賬號已存在", "Agent account already exists")
	add("agent.lineCodeInvalid", "代理线路编码无效", "代理線路編碼無效", "Agent line code invalid")
	add("agent.applyNotFound", "代理申请不存在", "代理申請不存在", "Agent apply not found")
	add("agent.applyNotPending", "申请不在待审核状态", "申請不在待審核狀態", "Agent apply is not pending")
	add("agent.applyRejectReasonRequired", "拒绝理由不能为空", "拒絕理由不能為空", "Reject reason required")
	add("agent.applyPendingExists", "该账号已有待审核申请", "該賬號已有待審核申請", "Pending apply already exists")
	add("agent.applyMemberCodeExists", "该会员已申请过代理", "該會員已申請過代理", "Member already applied")
	add("agent.applyAccountUsedByOther", "该账号已被其他代理使用", "該賬號已被其他代理使用", "Account already used by another agent")
	add("agent.depositTypeInvalid", "存款方式无效", "存款方式無效", "Invalid deposit type")
	add("agent.notFound", "代理不存在", "代理不存在", "Agent not found")
	add("agent.hasChildren", "代理有下级，无法删除", "代理有下級，無法刪除", "Agent has children, cannot delete")
	add("agent.cannotDeleteRoot", "根代理无法删除", "根代理無法刪除", "Root agent cannot delete")
	add("agent.isDesignated", "代理已被指定为默认代理线路，无法删除", "代理已被指定為默認代理線路，無法刪除", "Agent is designated as default agent line, cannot delete")
	add("activity.invalidType", "活动类型无效", "活動類型無效", "Invalid activity type")
	add("activity.invalidApplyMode", "参与模式无效", "參與模式無效", "Invalid apply mode")
	add("activity.invalidSection", "活动所属无效", "活動所屬無效", "Invalid activity section")
	add("activity.luckWheelSettingsRequired", "幸运转盘配置不能为空", "幸運轉盤配置不能為空", "Lucky wheel settings required")
	add("activity.notDraft", "仅草稿活动可执行此操作", "僅草稿活動可執行此操作", "Only draft activities allow this action")
	add("activity.checkInOngoing", "已有进行中的签到活动，不能发布第二个", "已有進行中的簽到活動，不能發布第二個", "An ongoing check-in activity already exists")
	add("activity.closed", "已结束活动不可修改自动审核配置", "已結束活動不可修改自動審核配置", "Closed activities cannot update auto audit settings")
	add("activity.notFound", "活动不存在", "活動不存在", "Activity not found")
	add("activity.orderNotFound", "订单不存在", "訂單不存在", "Order not found")
	add("activity.invalidId", "活动 ID 无效", "活動 ID 無效", "Invalid activity ID")
	add("activity.orderNotPending", "订单不在待审核状态", "訂單不在待審核狀態", "Order is not pending audit")
	add("activity.orderNotPendingClaim", "订单不在待领取状态", "訂單不在待領取狀態", "Order is not pending claim")
	add("activity.orderClaimExpired", "订单领取已过期", "訂單領取已過期", "Order claim has expired")
	add("activity.engineDisabled", "活动引擎未启动，无法通过审核", "活動引擎未啟動，無法通過審核", "Activity engine is disabled")
	add("activity.checkInCycleCompleted", "签到已全部完成，本期活动已结束", "簽到已全部完成，本期活動已結束", "All check-in days completed, this cycle has ended")
	add("activity.checkInNotNewbie", "该签到活动仅限活动开放后注册的新会员参与", "該簽到活動僅限活動開放後註冊的新會員參與", "This check-in activity is only available to members registered after the activity started")
	add("activity.alreadyParticipated", "您已经参与活动了", "您已經參與活動了", "You have already participated in this activity")
	add("activity.notManualApplyActivity", "该活动不是手动参与模式", "該活動不是手動參與模式", "Activity is not in manual apply mode")
	add("activity.invalidParamMissIP", "参数错误,IP为空", "參數錯誤,IP為空", "Invalid parameter, IP is empty")
	add("activity.invalidParamMissUdid", "参数错误,设备指纹为空", "參數錯誤,設備指紋為空", "Invalid parameter, device fingerprint is empty")
	add("activity.applyLimitIPExceeded", "同一IP参与活动次数已达到", "同一IP參與活動次數已達到", "Same IP apply limit exceeded")
	add("activity.applyLimitUdidExceeded", "同一设备参与活动次数已达到", "同一設備參與活動次數已達到", "Same device apply limit exceeded")
	add("activity.depositRewardTypeConflict", "该充值类型已有草稿或进行中的活动", "該充值類型已有草稿或進行中的活動", "An active draft or ongoing activity already exists for this deposit reward type")
	add("activity.ongoingTypeImmutable", "进行中的活动不可修改活动类型或充值类型", "進行中的活動不可修改活動類型或充值類型", "Cannot change activity type or deposit reward type while ongoing")
	add("activity.invalidDepositRewardType", "充值类型无效", "充值類型無效", "Invalid deposit reward type")
	add("activity.immutableFieldChanged", "进行中的活动不允许修改该字段", "進行中的活動不允許修改該欄位", "This field cannot be modified while the activity is ongoing")
	add("activity.depositClaimLimitNotMet", "完成充值才能领取奖励", "完成充值才能領取獎勵", "Complete deposit to claim reward")
	add("activity.bankClaimLimitNotMet", "完成银行卡绑定才能领取奖励", "完成銀行卡綁定才能領取獎勵", "Complete bank card binding to claim reward")
	add("activity.smsClaimLimitNotMet", "完成短信验证才能领取奖励", "完成短信驗證才能領取獎勵", "Complete SMS verification to claim reward")
	add("activity.emailClaimLimitNotMet", "完成邮箱验证才能领取奖励", "完成郵箱驗證才能領取獎勵", "Complete email verification to claim reward")
	add("activity.realnameClaimLimitNotMet", "完成姓名填写才能领取奖励", "完成姓名填寫才能領取獎勵", "Complete real name filling to claim reward")
	add("activity.checkInSettingsRequired", "签到活动配置不能为空", "簽到活動配置不能為空", "Check-in activity settings required")
	add("activity.checkInInvalidMode", "签到方式无效", "簽到方式無效", "Invalid check-in mode")
	add("activity.checkInInvalidRewardMode", "奖励方式无效", "獎勵方式無效", "Invalid check-in reward mode")
	add("activity.checkInApplyModeAuto", "签到活动仅支持自动参与", "簽到活動僅支持自動參與", "Check-in activities only support auto apply mode")
	add("activity.checkInPayoutAuto", "签到活动仅支持自动派发奖励", "簽到活動僅支持自動派發獎勵", "Check-in activities only support auto payout")
	add("activity.checkInPayoutRealtime", "签到活动派发时机固定为实时", "簽到活動派發時機固定為實時", "Check-in activities payout in real time only")
	add("activity.checkInCycleMode", "连续签到必须选择循环模式，累计签到可选择不循环或循环", "連續簽到必須選擇循環模式，累計簽到可選擇不循環或循環", "Consecutive check-in requires a cycle mode; cumulative check-in allows no-cycle or any cycle")
	add("agentDepositOrder.notFound", "存款订单不存在", "存款訂單不存在", "Deposit order not found")
	add("agentDepositOrder.notClaimable", "订单当前状态不可领取", "訂單當前狀態不可領取", "Order is not claimable")
	add("agentDepositOrder.alreadyClaimed", "订单已被其他审核人领取", "訂單已被其他審核人領取", "Order already claimed by another reviewer")
	add("agentDepositOrder.notClaimer", "您未领取该订单，无法操作", "您未領取該訂單，無法操作", "You have not claimed this order")
	add("agentDepositOrder.frozenOnlyUnfreeze", "订单已冻结，仅可解冻", "訂單已凍結，僅可解凍", "Order is frozen, can only be unfrozen")
	add("agentDepositOrder.notFrozen", "订单不在冻结状态", "訂單不在凍結狀態", "Order is not frozen")
	add("agentDepositOrder.rejectNotesRequired", "拒绝原因不能为空", "拒絕原因不能為空", "Reject reason is required")
	return out
}

// baseDataI18n 返回基础数据多语言数据
func baseDataI18n(i18nCode string) []*coreclient.I18NItem {
	var out []*coreclient.I18NItem
	addI18n := func(out *[]*coreclient.I18NItem, group, key, zh, hk, en string) {
		*out = append(*out,
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: group, TransKey: key, Lang: i18n.LangZH, Value: zh},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: group, TransKey: key, Lang: i18n.LangHK, Value: hk},
			&coreclient.I18NItem{I18NCode: i18nCode, I18NGroup: group, TransKey: key, Lang: i18n.LangEN, Value: en},
		)
	}

	const i18nGroupBase = "base" // 基础数据多语言分组
	// ==================== 时区 ====================

	// 全球
	addI18n(&out, i18nGroupBase, "base.timezone.etc_utc.name", "协调世界时", "協調世界時", "Coordinated Universal Time")

	// 北美洲
	addI18n(&out, i18nGroupBase, "base.timezone.america_new_york.name", "纽约时间", "紐約時間", "New York Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_chicago.name", "芝加哥时间", "芝加哥時間", "Chicago Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_denver.name", "丹佛时间", "丹佛時間", "Denver Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_los_angeles.name", "洛杉矶时间", "洛杉磯時間", "Los Angeles Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_toronto.name", "多伦多时间", "多倫多時間", "Toronto Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_vancouver.name", "温哥华时间", "溫哥華時間", "Vancouver Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_mexico_city.name", "墨西哥城时间", "墨西哥城時間", "Mexico City Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_tijuana.name", "蒂华纳时间", "蒂華納時間", "Tijuana Time")

	// 南美洲
	addI18n(&out, i18nGroupBase, "base.timezone.america_sao_paulo.name", "巴西利亚时间", "巴西利亞時間", "Brasilia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_manaus.name", "马瑙斯时间", "馬瑙斯時間", "Manaus Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_argentina_buenos_aires.name", "布宜诺斯艾利斯时间", "布宜諾斯艾利斯時間", "Buenos Aires Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_bogota.name", "波哥大时间", "波哥大時間", "Bogota Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_santiago.name", "圣地亚哥时间", "聖地牙哥時間", "Santiago Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_lima.name", "利马时间", "利馬時間", "Lima Time")

	// 欧洲
	addI18n(&out, i18nGroupBase, "base.timezone.europe_london.name", "伦敦时间", "倫敦時間", "London Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_berlin.name", "柏林时间", "柏林時間", "Berlin Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_paris.name", "巴黎时间", "巴黎時間", "Paris Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_rome.name", "罗马时间", "羅馬時間", "Rome Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_madrid.name", "马德里时间", "馬德里時間", "Madrid Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_lisbon.name", "里斯本时间", "里斯本時間", "Lisbon Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_amsterdam.name", "阿姆斯特丹时间", "阿姆斯特丹時間", "Amsterdam Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_zurich.name", "苏黎世时间", "蘇黎世時間", "Zurich Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_warsaw.name", "华沙时间", "華沙時間", "Warsaw Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_stockholm.name", "斯德哥尔摩时间", "斯德哥爾摩時間", "Stockholm Time")

	// 亚洲
	addI18n(&out, i18nGroupBase, "base.timezone.asia_tokyo.name", "日本标准时间", "日本標準時間", "Japan Standard Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_seoul.name", "韩国标准时间", "韓國標準時間", "Korea Standard Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_kolkata.name", "印度标准时间", "印度標準時間", "India Standard Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_ho_chi_minh.name", "越南时间", "越南時間", "Vietnam Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_manila.name", "菲律宾时间", "菲律賓時間", "Philippine Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_jakarta.name", "印度尼西亚西部时间", "印度尼西亞西部時間", "Western Indonesia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_makassar.name", "印度尼西亚中部时间", "印度尼西亞中部時間", "Central Indonesia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_jayapura.name", "印度尼西亚东部时间", "印度尼西亞東部時間", "Eastern Indonesia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_kuala_lumpur.name", "马来西亚时间", "馬來西亞時間", "Malaysia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_bangkok.name", "泰国时间", "泰國時間", "Thailand Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_singapore.name", "新加坡标准时间", "新加坡標準時間", "Singapore Standard Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_dubai.name", "迪拜时间", "杜拜時間", "Dubai Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_riyadh.name", "利雅得时间", "利雅得時間", "Riyadh Time")

	// 非洲
	addI18n(&out, i18nGroupBase, "base.timezone.africa_johannesburg.name", "约翰内斯堡时间", "約翰尼斯堡時間", "Johannesburg Time")
	addI18n(&out, i18nGroupBase, "base.timezone.africa_cairo.name", "开罗时间", "開羅時間", "Cairo Time")
	addI18n(&out, i18nGroupBase, "base.timezone.africa_lagos.name", "拉各斯时间", "拉各斯時間", "Lagos Time")
	addI18n(&out, i18nGroupBase, "base.timezone.africa_nairobi.name", "内罗毕时间", "奈洛比時間", "Nairobi Time")
	addI18n(&out, i18nGroupBase, "base.timezone.africa_casablanca.name", "卡萨布兰卡时间", "卡薩布蘭卡時間", "Casablanca Time")

	// 大洋洲
	addI18n(&out, i18nGroupBase, "base.timezone.australia_sydney.name", "悉尼时间", "雪梨時間", "Sydney Time")
	addI18n(&out, i18nGroupBase, "base.timezone.australia_brisbane.name", "布里斯班时间", "布里斯本時間", "Brisbane Time")
	addI18n(&out, i18nGroupBase, "base.timezone.australia_adelaide.name", "阿德莱德时间", "阿德雷德時間", "Adelaide Time")
	addI18n(&out, i18nGroupBase, "base.timezone.australia_perth.name", "珀斯时间", "伯斯時間", "Perth Time")
	addI18n(&out, i18nGroupBase, "base.timezone.pacific_auckland.name", "奥克兰时间", "奧克蘭時間", "Auckland Time")

	// ==================== 货币 ====================

	// 数字货币
	addI18n(&out, i18nGroupBase, "base.currency.usdt.name", "泰达币", "泰達幣", "Tether")

	// 北美洲
	addI18n(&out, i18nGroupBase, "base.currency.usd.name", "美元", "美元", "US Dollar")
	addI18n(&out, i18nGroupBase, "base.currency.cad.name", "加拿大元", "加拿大元", "Canadian Dollar")
	addI18n(&out, i18nGroupBase, "base.currency.mxn.name", "墨西哥比索", "墨西哥披索", "Mexican Peso")

	// 南美洲
	addI18n(&out, i18nGroupBase, "base.currency.brl.name", "巴西雷亚尔", "巴西雷亞爾", "Brazilian Real")
	addI18n(&out, i18nGroupBase, "base.currency.ars.name", "阿根廷比索", "阿根廷披索", "Argentine Peso")
	addI18n(&out, i18nGroupBase, "base.currency.cop.name", "哥伦比亚比索", "哥倫比亞披索", "Colombian Peso")
	addI18n(&out, i18nGroupBase, "base.currency.clp.name", "智利比索", "智利披索", "Chilean Peso")
	addI18n(&out, i18nGroupBase, "base.currency.pen.name", "秘鲁索尔", "秘魯索爾", "Peruvian Sol")

	// 欧洲
	addI18n(&out, i18nGroupBase, "base.currency.gbp.name", "英镑", "英鎊", "British Pound")
	addI18n(&out, i18nGroupBase, "base.currency.eur.name", "欧元", "歐元", "Euro")
	addI18n(&out, i18nGroupBase, "base.currency.chf.name", "瑞士法郎", "瑞士法郎", "Swiss Franc")
	addI18n(&out, i18nGroupBase, "base.currency.pln.name", "波兰兹罗提", "波蘭茲羅提", "Polish Zloty")
	addI18n(&out, i18nGroupBase, "base.currency.sek.name", "瑞典克朗", "瑞典克朗", "Swedish Krona")

	// 亚洲
	addI18n(&out, i18nGroupBase, "base.currency.jpy.name", "日元", "日圓", "Japanese Yen")
	addI18n(&out, i18nGroupBase, "base.currency.krw.name", "韩元", "韓元", "South Korean Won")
	addI18n(&out, i18nGroupBase, "base.currency.inr.name", "印度卢比", "印度盧比", "Indian Rupee")
	addI18n(&out, i18nGroupBase, "base.currency.vnd.name", "越南盾", "越南盾", "Vietnamese Dong")
	addI18n(&out, i18nGroupBase, "base.currency.php.name", "菲律宾比索", "菲律賓比索", "Philippine Peso")
	addI18n(&out, i18nGroupBase, "base.currency.idr.name", "印度尼西亚卢比", "印度尼西亞盧比", "Indonesian Rupiah")
	addI18n(&out, i18nGroupBase, "base.currency.myr.name", "马来西亚林吉特", "馬來西亞林吉特", "Malaysian Ringgit")
	addI18n(&out, i18nGroupBase, "base.currency.thb.name", "泰铢", "泰銖", "Thai Baht")
	addI18n(&out, i18nGroupBase, "base.currency.sgd.name", "新加坡元", "新加坡元", "Singapore Dollar")
	addI18n(&out, i18nGroupBase, "base.currency.aed.name", "阿联酋迪拉姆", "阿聯酋迪拉姆", "UAE Dirham")
	addI18n(&out, i18nGroupBase, "base.currency.sar.name", "沙特里亚尔", "沙特里亞爾", "Saudi Riyal")

	// 非洲
	addI18n(&out, i18nGroupBase, "base.currency.zar.name", "南非兰特", "南非蘭特", "South African Rand")
	addI18n(&out, i18nGroupBase, "base.currency.egp.name", "埃及镑", "埃及鎊", "Egyptian Pound")
	addI18n(&out, i18nGroupBase, "base.currency.ngn.name", "尼日利亚奈拉", "奈及利亞奈拉", "Nigerian Naira")
	addI18n(&out, i18nGroupBase, "base.currency.kes.name", "肯尼亚先令", "肯亞先令", "Kenyan Shilling")
	addI18n(&out, i18nGroupBase, "base.currency.mad.name", "摩洛哥迪拉姆", "摩洛哥迪拉姆", "Moroccan Dirham")

	// 大洋洲
	addI18n(&out, i18nGroupBase, "base.currency.aud.name", "澳大利亚元", "澳大利亞元", "Australian Dollar")
	addI18n(&out, i18nGroupBase, "base.currency.nzd.name", "新西兰元", "紐西蘭元", "New Zealand Dollar")

	// ==================== 国家地区 ====================

	// 北美洲
	addI18n(&out, i18nGroupBase, "base.region.us.name", "美国", "美國", "United States")
	addI18n(&out, i18nGroupBase, "base.region.ca.name", "加拿大", "加拿大", "Canada")
	addI18n(&out, i18nGroupBase, "base.region.mx.name", "墨西哥", "墨西哥", "Mexico")

	// 南美洲
	addI18n(&out, i18nGroupBase, "base.region.br.name", "巴西", "巴西", "Brazil")
	addI18n(&out, i18nGroupBase, "base.region.ar.name", "阿根廷", "阿根廷", "Argentina")
	addI18n(&out, i18nGroupBase, "base.region.co.name", "哥伦比亚", "哥倫比亞", "Colombia")
	addI18n(&out, i18nGroupBase, "base.region.cl.name", "智利", "智利", "Chile")
	addI18n(&out, i18nGroupBase, "base.region.pe.name", "秘鲁", "秘魯", "Peru")

	// 欧洲
	addI18n(&out, i18nGroupBase, "base.region.gb.name", "英国", "英國", "United Kingdom")
	addI18n(&out, i18nGroupBase, "base.region.de.name", "德国", "德國", "Germany")
	addI18n(&out, i18nGroupBase, "base.region.fr.name", "法国", "法國", "France")
	addI18n(&out, i18nGroupBase, "base.region.it.name", "意大利", "意大利", "Italy")
	addI18n(&out, i18nGroupBase, "base.region.es.name", "西班牙", "西班牙", "Spain")
	addI18n(&out, i18nGroupBase, "base.region.pt.name", "葡萄牙", "葡萄牙", "Portugal")
	addI18n(&out, i18nGroupBase, "base.region.nl.name", "荷兰", "荷蘭", "Netherlands")
	addI18n(&out, i18nGroupBase, "base.region.ch.name", "瑞士", "瑞士", "Switzerland")
	addI18n(&out, i18nGroupBase, "base.region.pl.name", "波兰", "波蘭", "Poland")
	addI18n(&out, i18nGroupBase, "base.region.se.name", "瑞典", "瑞典", "Sweden")

	// 亚洲
	addI18n(&out, i18nGroupBase, "base.region.jp.name", "日本", "日本", "Japan")
	addI18n(&out, i18nGroupBase, "base.region.kr.name", "韩国", "韓國", "South Korea")
	addI18n(&out, i18nGroupBase, "base.region.in.name", "印度", "印度", "India")
	addI18n(&out, i18nGroupBase, "base.region.vn.name", "越南", "越南", "Vietnam")
	addI18n(&out, i18nGroupBase, "base.region.ph.name", "菲律宾", "菲律賓", "Philippines")
	addI18n(&out, i18nGroupBase, "base.region.id.name", "印度尼西亚", "印度尼西亞", "Indonesia")
	addI18n(&out, i18nGroupBase, "base.region.my.name", "马来西亚", "馬來西亞", "Malaysia")
	addI18n(&out, i18nGroupBase, "base.region.th.name", "泰国", "泰國", "Thailand")
	addI18n(&out, i18nGroupBase, "base.region.sg.name", "新加坡", "新加坡", "Singapore")
	addI18n(&out, i18nGroupBase, "base.region.ae.name", "阿联酋", "阿聯酋", "United Arab Emirates")
	addI18n(&out, i18nGroupBase, "base.region.sa.name", "沙特阿拉伯", "沙特阿拉伯", "Saudi Arabia")

	// 非洲
	addI18n(&out, i18nGroupBase, "base.region.za.name", "南非", "南非", "South Africa")
	addI18n(&out, i18nGroupBase, "base.region.eg.name", "埃及", "埃及", "Egypt")
	addI18n(&out, i18nGroupBase, "base.region.ng.name", "尼日利亚", "尼日利亞", "Nigeria")
	addI18n(&out, i18nGroupBase, "base.region.ke.name", "肯尼亚", "肯尼亞", "Kenya")
	addI18n(&out, i18nGroupBase, "base.region.ma.name", "摩洛哥", "摩洛哥", "Morocco")

	// 大洋洲
	addI18n(&out, i18nGroupBase, "base.region.au.name", "澳大利亚", "澳大利亞", "Australia")
	addI18n(&out, i18nGroupBase, "base.region.nz.name", "新西兰", "新西蘭", "New Zealand")

	addI18n(&out, i18nGroupBase, "base.region.cn.name", "中国", "中國", "China")
	addI18n(&out, i18nGroupBase, "base.region.tw.name", "台湾", "台灣", "Taiwan")
	addI18n(&out, i18nGroupBase, "base.region.hk.name", "香港", "香港", "Hong Kong")
	addI18n(&out, i18nGroupBase, "base.region.mo.name", "澳门", "澳門", "Macau")
	addI18n(&out, i18nGroupBase, "base.region.il.name", "以色列", "以色列", "Israel")
	addI18n(&out, i18nGroupBase, "base.region.cu.name", "古巴", "古巴", "Cuba")
	addI18n(&out, i18nGroupBase, "base.region.ir.name", "伊朗", "伊朗", "Iran")
	addI18n(&out, i18nGroupBase, "base.region.ss.name", "南苏丹", "南蘇丹", "South Sudan")
	addI18n(&out, i18nGroupBase, "base.region.sd.name", "苏丹", "蘇丹", "Sudan")
	addI18n(&out, i18nGroupBase, "base.region.sy.name", "叙利亚", "敘利亞", "Syria")
	addI18n(&out, i18nGroupBase, "base.region.dz.name", "阿尔及利亚", "阿爾及利亞", "Algeria")
	addI18n(&out, i18nGroupBase, "base.region.ao.name", "安哥拉", "安哥拉", "Angola")
	addI18n(&out, i18nGroupBase, "base.region.bo.name", "玻利维亚", "玻利維亞", "Bolivia")
	addI18n(&out, i18nGroupBase, "base.region.bg.name", "保加利亚", "保加利亞", "Bulgaria")
	addI18n(&out, i18nGroupBase, "base.region.bf.name", "布基纳法索", "布基納法索", "Burkina Faso")
	addI18n(&out, i18nGroupBase, "base.region.cm.name", "喀麦隆", "喀麥隆", "Cameroon")
	addI18n(&out, i18nGroupBase, "base.region.ci.name", "科特迪瓦", "科特迪瓦", "Côte d'Ivoire")
	addI18n(&out, i18nGroupBase, "base.region.cd.name", "刚果（金）", "剛果（金）", "Congo (Kinshasa)")
	addI18n(&out, i18nGroupBase, "base.region.ht.name", "海地", "海地", "Haiti")
	addI18n(&out, i18nGroupBase, "base.region.la.name", "老挝", "老撾", "Laos")
	addI18n(&out, i18nGroupBase, "base.region.lb.name", "黎巴嫩", "黎巴嫩", "Lebanon")
	addI18n(&out, i18nGroupBase, "base.region.mc.name", "摩纳哥", "摩納哥", "Monaco")
	addI18n(&out, i18nGroupBase, "base.region.mz.name", "莫桑比克", "莫桑比克", "Mozambique")
	addI18n(&out, i18nGroupBase, "base.region.na.name", "纳米比亚", "納米比亞", "Namibia")
	addI18n(&out, i18nGroupBase, "base.region.np.name", "尼泊尔", "尼泊爾", "Nepal")
	addI18n(&out, i18nGroupBase, "base.region.ve.name", "委内瑞拉", "委內瑞拉", "Venezuela")
	addI18n(&out, i18nGroupBase, "base.region.vg.name", "英属维尔京群岛", "英屬維爾京群島", "British Virgin Islands")
	addI18n(&out, i18nGroupBase, "base.region.ye.name", "也门", "也門", "Yemen")
	addI18n(&out, i18nGroupBase, "base.region.kp.name", "朝鲜", "朝鮮", "North Korea")
	addI18n(&out, i18nGroupBase, "base.region.mm.name", "缅甸", "緬甸", "Myanmar")
	addI18n(&out, i18nGroupBase, "base.region.kh.name", "柬埔寨", "柬埔寨", "Cambodia")
	addI18n(&out, i18nGroupBase, "base.region.dk.name", "丹麦", "丹麥", "Denmark")
	addI18n(&out, i18nGroupBase, "base.region.bs.name", "巴哈马", "巴哈馬", "Bahamas")
	addI18n(&out, i18nGroupBase, "base.region.ro.name", "罗马尼亚", "羅馬尼亞", "Romania")
	addI18n(&out, i18nGroupBase, "base.region.gi.name", "直布罗陀", "直布羅陀", "Gibraltar")
	addI18n(&out, i18nGroupBase, "base.region.mt.name", "马耳他", "馬耳他", "Malta")
	addI18n(&out, i18nGroupBase, "base.region.lt.name", "立陶宛", "立陶宛", "Lithuania")
	addI18n(&out, i18nGroupBase, "base.region.lv.name", "拉脱维亚", "拉脫維亞", "Latvia")
	addI18n(&out, i18nGroupBase, "base.region.ee.name", "爱沙尼亚", "愛沙尼亞", "Estonia")
	addI18n(&out, i18nGroupBase, "base.region.gg.name", "根西岛", "根西島", "Guernsey")
	addI18n(&out, i18nGroupBase, "base.region.rs.name", "塞尔维亚", "塞爾維亞", "Serbia")
	addI18n(&out, i18nGroupBase, "base.region.im.name", "马恩岛", "馬恩島", "Isle of Man")
	addI18n(&out, i18nGroupBase, "base.region.gr.name", "希腊", "希臘", "Greece")
	addI18n(&out, i18nGroupBase, "base.region.by.name", "白俄罗斯", "白俄羅斯", "Belarus")
	addI18n(&out, i18nGroupBase, "base.region.ua.name", "乌克兰", "烏克蘭", "Ukraine")
	addI18n(&out, i18nGroupBase, "base.region.be.name", "比利时", "比利時", "Belgium")
	addI18n(&out, i18nGroupBase, "base.region.ge.name", "格鲁吉亚", "格魯吉亞", "Georgia")
	addI18n(&out, i18nGroupBase, "base.region.ru.name", "俄罗斯", "俄羅斯", "Russia")
	addI18n(&out, i18nGroupBase, "base.region.cy.name", "塞浦路斯", "塞浦路斯", "Cyprus")
	return out
}
