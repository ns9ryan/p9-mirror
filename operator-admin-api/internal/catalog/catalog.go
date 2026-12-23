package catalog

import (
	"net/http"

	"oa.98ent.com/p9/core/rpc/coreclient"
)

const (
	menuTypeDir    int32 = 0
	menuTypeMenu   int32 = 1
	menuTypeButton int32 = 2

	serviceName = "operator-admin-api"
)

// CatalogReq 菜单、API目录、多语言数据种子数据
func catalogReq(code string) *coreclient.RegisterCatalogReq {
	return &coreclient.RegisterCatalogReq{
		Menus: []*coreclient.RegisterMenuReq{
			{
				Name:     "System",            // 系统管理父目录，确保站点设置有可绑定的父级。
				Title:    "menu.route.system", // 系统管理三语言标题。
				Path:     "/system",           // 现有系统管理路由。
				MenuType: menuTypeDir,         // 目录菜单，不绑定页面组件。
				Sort:     10,                  // 保持系统管理目录顺序。
			},
			{
				Name:       "siteConfig",                      // 复用已有站点设置菜单名称，避免大小写不同产生重复入口。
				Title:      "menu.route.siteConfig",           // 站点设置三语言标题。
				Path:       "/system/siteConfig",              // 前端站点设置页面路径。
				MenuType:   menuTypeMenu,                      // 页面菜单，默认显示并启用。
				Component:  "system/siteConfig/index",         // 前端页面组件，不带.vue后缀。
				ParentName: "System",                          // 归属现有系统管理目录。
				Sort:       17,                                // 系统管理下的同级顺序。
				Apis:       apiRefs(apiGet("/operator/info")), // 页面只读：查看本站配置。
			},
			// 站点设置按钮权限：保存类接口，图片上传随保存按钮一起开通。
			{
				Name:       "SiteSettingsSave",
				Title:      "menu.route.siteSettingsSave",
				MenuType:   menuTypeButton,
				Permission: "site:settings:save",
				ParentName: "siteConfig",
				Sort:       171,
				Apis:       apiRefs(apiPut("/operator/settings"), apiPost("/resource/upload")),
			},
			{
				Name:       "SiteRegionsUpdate",
				Title:      "menu.route.siteRegionsUpdate",
				MenuType:   menuTypeButton,
				Permission: "site:regions:update",
				ParentName: "siteConfig",
				Sort:       172,
				Apis:       apiRefs(apiPut("/operator/regions")),
			},
			{
				Name:       "SiteLanguagesUpdate",
				Title:      "menu.route.siteLanguagesUpdate",
				MenuType:   menuTypeButton,
				Permission: "site:languages:update",
				ParentName: "siteConfig",
				Sort:       173,
				Apis:       apiRefs(apiPut("/operator/languages")),
			},

			{
				Name:      "Dashboard",
				Title:     "menu.route.dashboard",
				MenuType:  menuTypeMenu,
				Path:      "/dashboard",
				Component: "dashboard/index",
				Sort:      1,
			},

			// 会员管理
			{
				Name:     "MemberManage",
				Title:    "menu.memberManage",
				MenuType: menuTypeDir,
				Path:     "/member",
				Sort:     10,
			},
			{
				Name:       "MemberManageList",
				Title:      "menu.memberManage.list",
				MenuType:   menuTypeMenu,
				Path:       "/member/list",
				Component:  "memberManage/index",
				ParentName: "MemberManage",
				Sort:       11,
				Apis: apiRefs(
					apiGet("/member/list"),
					apiGet("/member/detail"),
					apiGet("/member/images"),
				),
			},

			// 会员列表按钮权限
			{
				Name:       "MemberSearchByCode",
				Title:      "menu.route.memberSearchByCode",
				MenuType:   menuTypeButton,
				Permission: "member:search:code",
				ParentName: "MemberManageList",
				Sort:       111,
				Apis:       apiRefs(apiGet("/member/search/code")),
			},
			{
				Name:       "MemberCreate",
				Title:      "menu.route.memberCreate",
				MenuType:   menuTypeButton,
				Permission: "member:create",
				ParentName: "MemberManageList",
				Sort:       112,
				Apis:       apiRefs(apiPost("/member/create"), apiPost("/agent/list")),
			},
			{
				Name:       "MemberBatchCreate",
				Title:      "menu.route.memberBatchCreate",
				MenuType:   menuTypeButton,
				Permission: "member:batch-create",
				ParentName: "MemberManageList",
				Sort:       113,
				Apis:       apiRefs(apiPost("/member/batch/create"), apiPost("/agent/list")),
			},
			{
				Name:       "MemberExport",
				Title:      "menu.route.memberExport",
				MenuType:   menuTypeButton,
				Permission: "member:export",
				ParentName: "MemberManageList",
				Sort:       114,
				Apis:       apiRefs(apiPost("/member/export/v2")),
			},
			{
				Name:       "MemberStatusUpdate",
				Title:      "menu.route.memberStatusUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:status:update",
				ParentName: "MemberManageList",
				Sort:       115,
				Apis:       apiRefs(apiPost("/member/status/update")),
			},
			{
				Name:       "MemberPasswordReset",
				Title:      "menu.route.memberPasswordReset",
				MenuType:   menuTypeButton,
				Permission: "member:password:reset",
				ParentName: "MemberManageList",
				Sort:       116,
				Apis:       apiRefs(apiPost("/member/password/reset")),
			},
			{
				Name:       "MemberAuthErrorsReset",
				Title:      "menu.route.memberAuthErrorsReset",
				MenuType:   menuTypeButton,
				Permission: "member:auth-errors:reset",
				ParentName: "MemberManageList",
				Sort:       117,
				Apis:       apiRefs(apiPost("/member/auth/errors/reset")),
			},
			{
				Name:       "MemberContactUpdate",
				Title:      "menu.route.memberContactUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:contact:update",
				ParentName: "MemberManageList",
				Sort:       118,
				Apis:       apiRefs(apiPost("/member/contact/update")),
			},
			{
				Name:       "MemberContactCodeSend",
				Title:      "menu.route.memberContactCodeSend",
				MenuType:   menuTypeButton,
				Permission: "member:contact-code:send",
				ParentName: "MemberManageList",
				Sort:       119,
				Apis:       apiRefs(apiPost("/member/contact/binding-codes/send")),
			},
			{
				Name:       "MemberRemarkUpdate",
				Title:      "menu.route.memberRemarkUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:remark:update",
				ParentName: "MemberManageList",
				Sort:       120,
				Apis:       apiRefs(apiPost("/member/remark/update")),
			},
			{
				Name:       "MemberChatUpdate",
				Title:      "menu.route.memberChatUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:chat:update",
				ParentName: "MemberManageList",
				Sort:       121,
				Apis:       apiRefs(apiPost("/member/chat/update")),
			},
			{
				Name:       "MemberBettingUpdate",
				Title:      "menu.route.memberBettingUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:betting:update",
				ParentName: "MemberManageList",
				Sort:       122,
				Apis:       apiRefs(apiPost("/member/betting/update")),
			},
			{
				Name:       "MemberWithdrawalUpdate",
				Title:      "menu.route.memberWithdrawalUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:withdrawal:update",
				ParentName: "MemberManageList",
				Sort:       123,
				Apis:       apiRefs(apiPost("/member/withdrawal/update")),
			},
			{
				Name:       "MemberLevelAutoUpdate",
				Title:      "menu.route.memberLevelAutoUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:level:auto-update",
				ParentName: "MemberManageList",
				Sort:       124,
				Apis:       apiRefs(apiPost("/member/level/auto/update")),
			},
			{
				Name:       "MemberLevelFixedUpdate",
				Title:      "menu.route.memberLevelFixedUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:level:fixed-update",
				ParentName: "MemberManageList",
				Sort:       125,
				Apis:       apiRefs(apiPost("/member/level/fixed/update")),
			},

			// 层级管理: 自动层级和固定层级在同一页面内切换
			{
				Name:       "MemberLevel",
				Title:      "menu.route.memberLevel",
				MenuType:   menuTypeMenu,
				Path:       "/member/level",
				Component:  "memberManage/level/index",
				ParentName: "MemberManage",
				Sort:       12,
				Apis:       apiRefs(apiGet("/member/auto-level/list"), apiGet("/member/fixed-level/list")),
			},

			// VIP 管理: 基础设置、等级配置和图标设置在同一页面内切换
			{
				Name:       "MemberVip",
				Title:      "menu.route.memberVip",
				MenuType:   menuTypeMenu,
				Path:       "/member/vip",
				Component:  "memberManage/vip/index",
				ParentName: "MemberManage",
				Sort:       13,
				Apis: apiRefs(
					apiGet("/member/vip/config"),
					apiGet("/member/vip/level/list"),
					apiGet("/member/vip/level/detail"),
					apiGet("/member/vip/icon/list"),
				),
			},

			{
				Name:       "MemberContactBindingCodeList",
				Title:      "menu.route.memberContactBindingCodeList",
				MenuType:   menuTypeMenu,
				Path:       "/member/contact/binding-codes/list",
				Component:  "memberManage/contactBindingCodes/index",
				ParentName: "MemberManage",
				Sort:       14,
				Apis:       apiRefs(apiGet("/member/contact/binding-codes/list")),
			},
			{
				Name:       "MemberAuditLog",
				Title:      "menu.route.memberAuditLog",
				MenuType:   menuTypeMenu,
				Path:       "/member/log-center",
				Component:  "memberManage/log-center/index",
				ParentName: "MemberManage",
				Sort:       15,
			},

			// 自动层级按钮权限
			{
				Name:       "MemberAutoLevelCreate",
				Title:      "menu.route.memberAutoLevelCreate",
				MenuType:   menuTypeButton,
				Permission: "member:auto-level:create",
				ParentName: "MemberLevel",
				Sort:       121,
				Apis:       apiRefs(apiPost("/member/auto-level/create")),
			},

			// 固定层级按钮权限
			{
				Name:       "MemberFixedLevelCreate",
				Title:      "menu.route.memberFixedLevelCreate",
				MenuType:   menuTypeButton,
				Permission: "member:fixed-level:create",
				ParentName: "MemberLevel",
				Sort:       122,
				Apis:       apiRefs(apiPost("/member/fixed-level/create")),
			},
			{
				Name:       "MemberFixedLevelUpdate",
				Title:      "menu.route.memberFixedLevelUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:fixed-level:update",
				ParentName: "MemberLevel",
				Sort:       123,
				Apis:       apiRefs(apiPost("/member/fixed-level/update")),
			},
			{
				Name:       "MemberFixedLevelDelete",
				Title:      "menu.route.memberFixedLevelDelete",
				MenuType:   menuTypeButton,
				Permission: "member:fixed-level:delete",
				ParentName: "MemberLevel",
				Sort:       124,
				Apis:       apiRefs(apiPost("/member/fixed-level/delete")),
			},

			// VIP 管理按钮权限：图片上传随等级、图标的写按钮一起开通
			{
				Name:       "MemberVipConfigUpdate",
				Title:      "menu.route.memberVipConfigUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:vip:config-update",
				ParentName: "MemberVip",
				Sort:       131,
				Apis:       apiRefs(apiPost("/member/vip/config/update")),
			},
			{
				Name:       "MemberVipLevelCreate",
				Title:      "menu.route.memberVipLevelCreate",
				MenuType:   menuTypeButton,
				Permission: "member:vip:level-create",
				ParentName: "MemberVip",
				Sort:       132,
				Apis:       apiRefs(apiPost("/member/vip/level/create"), apiPost("/resource/upload")),
			},
			{
				Name:       "MemberVipLevelUpdate",
				Title:      "menu.route.memberVipLevelUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:vip:level-update",
				ParentName: "MemberVip",
				Sort:       133,
				Apis:       apiRefs(apiPost("/member/vip/level/update"), apiPost("/resource/upload")),
			},
			{
				Name:       "MemberVipLevelDelete",
				Title:      "menu.route.memberVipLevelDelete",
				MenuType:   menuTypeButton,
				Permission: "member:vip:level-delete",
				ParentName: "MemberVip",
				Sort:       134,
				Apis:       apiRefs(apiPost("/member/vip/level/delete")),
			},
			{
				Name:       "MemberVipIconUpdate",
				Title:      "menu.route.memberVipIconUpdate",
				MenuType:   menuTypeButton,
				Permission: "member:vip:icon-update",
				ParentName: "MemberVip",
				Sort:       135,
				Apis:       apiRefs(apiPost("/member/vip/icon/update"), apiPost("/resource/upload")),
			},
			{
				Name:       "MemberVipIconReset",
				Title:      "menu.route.memberVipIconReset",
				MenuType:   menuTypeButton,
				Permission: "member:vip:icon-reset",
				ParentName: "MemberVip",
				Sort:       136,
				Apis:       apiRefs(apiPost("/member/vip/icon/reset")),
			},

			// 代理管理
			{
				Name:     "Agent",
				Title:    "menu.route.agent",
				MenuType: menuTypeDir,
				Path:     "/agent",
				Sort:     20,
			},
			{
				Name:       "AgentList",
				Title:      "menu.route.agentList",
				MenuType:   menuTypeMenu,
				Path:       "/agent/list",
				Component:  "agent/list/index",
				ParentName: "Agent",
				Sort:       21,
				Apis: apiRefs(
					apiPost("/agent/list"),
					apiGet("/agent/operator/list"),
					apiGet("/agent/line/defaults"),
					apiGet("/agent/level/list"),
				),
			},
			{
				Name:       "AgentTree",
				Title:      "menu.route.agentTree",
				MenuType:   menuTypeMenu,
				Path:       "/agent/tree",
				Component:  "agent/tree/index",
				ParentName: "Agent",
				HideMenu:   1,
				Sort:       22,
				Apis:       apiRefs(apiGet("/agent/tree/node"), apiGet("/agent/tree/ancestors")),
			},
			{
				Name:       "AgentConfig",
				Title:      "menu.route.agentConfig",
				MenuType:   menuTypeMenu,
				Path:       "/agent/config",
				Component:  "agent/config/index",
				ParentName: "Agent",
				HideMenu:   1,
				Sort:       23,
				Apis:       apiRefs(apiGet("/agent/config"), apiGet("/agent/line/defaults")),
			},
			{
				Name:       "AgentLevel",
				Title:      "menu.route.agentLevel",
				MenuType:   menuTypeMenu,
				Path:       "/agent/level",
				Component:  "agent/level/index",
				ParentName: "Agent",
				HideMenu:   1,
				Sort:       24,
				Apis:       apiRefs(apiGet("/agent/level/list")),
			},
			{
				Name:       "AgentApply",
				Title:      "menu.route.agentApply",
				MenuType:   menuTypeMenu,
				Path:       "/agent/apply",
				Component:  "agent/apply/index",
				ParentName: "Agent",
				HideMenu:   1,
				Sort:       25,
				Apis:       apiRefs(apiPost("/agent/apply/list")),
			},
			{
				Name:       "AgentLoginLog",
				Title:      "menu.route.agentLoginLog",
				MenuType:   menuTypeMenu,
				Path:       "/agent/login-log",
				Component:  "agent/login-log/index",
				ParentName: "Agent",
				Sort:       26,
				Apis:       apiRefs(apiPost("/agent/login-log/list")),
			},
			{
				Name:       "AgentAuditLog",
				Title:      "menu.route.agentAuditLog",
				MenuType:   menuTypeMenu,
				Path:       "/agent/log-center",
				Component:  "agent/log-center/index",
				ParentName: "Agent",
				Sort:       261,
			},
			{
				Name:       "AgentLoginAssociation",
				Title:      "menu.route.agentLoginAssociation",
				MenuType:   menuTypeMenu,
				Path:       "/agent/login-association",
				Component:  "agent/login-association/index",
				ParentName: "Agent",
				Sort:       27,
				Apis:       apiRefs(apiPost("/agent/login-log/associations")),
			},
			{
				Name:       "AgentCreate",
				Title:      "menu.route.agentCreate",
				MenuType:   menuTypeButton,
				Permission: "agent:create",
				ParentName: "AgentList",
				Sort:       211,
				Apis:       apiRefs(apiPost("/agent/create")),
			},
			{
				Name:       "AgentSearch",
				Title:      "menu.route.agentSearch",
				MenuType:   menuTypeButton,
				Permission: "agent:search",
				ParentName: "AgentList",
				Sort:       212,
				Apis:       apiRefs(apiPost("/agent/search")),
			},
			{
				Name:       "AgentProfileGet",
				Title:      "menu.route.agentProfileGet",
				MenuType:   menuTypeButton,
				Permission: "agent:profile:get",
				ParentName: "AgentList",
				Sort:       213,
				Apis:       apiRefs(apiGet("/agent/profile")),
			},
			{
				Name:       "AgentPasswordReset",
				Title:      "menu.route.agentPasswordReset",
				MenuType:   menuTypeButton,
				Permission: "agent:password:reset",
				ParentName: "AgentList",
				Sort:       214,
				Apis:       apiRefs(apiPost("/agent/password/reset")),
			},
			{
				Name:       "AgentWithdrawPasswordReset",
				Title:      "menu.route.agentWithdrawPasswordReset",
				MenuType:   menuTypeButton,
				Permission: "agent:withdraw-password:reset",
				ParentName: "AgentList",
				Sort:       215,
				Apis:       apiRefs(apiPost("/agent/withdraw-password/reset")),
			},
			{
				Name:       "AgentShareRateUpdate",
				Title:      "menu.route.agentShareRateUpdate",
				MenuType:   menuTypeButton,
				Permission: "agent:share-rate:update",
				ParentName: "AgentList",
				Sort:       216,
				Apis:       apiRefs(apiPost("/agent/share-rate/update")),
			},
			{
				Name:       "AgentPayoutUpdate",
				Title:      "menu.route.agentPayoutUpdate",
				MenuType:   menuTypeButton,
				Permission: "agent:payout:update",
				ParentName: "AgentList",
				Sort:       217,
				Apis:       apiRefs(apiPost("/agent/payout-restricted/update")),
			},
			{
				Name:       "AgentStatusUpdate",
				Title:      "menu.route.agentStatusUpdate",
				MenuType:   menuTypeButton,
				Permission: "agent:status:update",
				ParentName: "AgentList",
				Sort:       218,
				Apis:       apiRefs(apiPost("/agent/status/update")),
			},
			{
				Name:       "AgentRemarkUpdate",
				Title:      "menu.route.agentRemarkUpdate",
				MenuType:   menuTypeButton,
				Permission: "agent:remark:update",
				ParentName: "AgentList",
				Sort:       219,
				Apis:       apiRefs(apiPost("/agent/remark/update")),
			},
			{
				Name:       "AgentProfileUpdate",
				Title:      "menu.route.agentProfileUpdate",
				MenuType:   menuTypeButton,
				Permission: "agent:profile:update",
				ParentName: "AgentList",
				Sort:       220,
				Apis:       apiRefs(apiPost("/agent/profile/update")),
			},
			{
				Name:       "AgentOpLogs",
				Title:      "menu.route.agentOpLogs",
				MenuType:   menuTypeButton,
				Permission: "agent:op-log:list",
				ParentName: "AgentList",
				Sort:       221,
				Apis:       apiRefs(apiGet("/agent/op-logs")),
			},
			{
				Name:       "AgentConfigUpdate",
				Title:      "menu.route.agentConfigUpdate",
				MenuType:   menuTypeButton,
				Permission: "agent:config:update",
				ParentName: "AgentConfig",
				Sort:       231,
				Apis:       apiRefs(apiPost("/agent/config/update")),
			},
			{
				Name:       "AgentLevelUpdate",
				Title:      "menu.route.agentLevelUpdate",
				MenuType:   menuTypeButton,
				Permission: "agent:level:update",
				ParentName: "AgentLevel",
				Sort:       241,
				Apis:       apiRefs(apiPost("/agent/level/update")),
			},
			{
				Name:       "AgentApplyReview",
				Title:      "menu.route.agentApplyReview",
				MenuType:   menuTypeButton,
				Permission: "agent:apply:review",
				ParentName: "AgentApply",
				HideMenu:   1,
				Sort:       251,
				Apis:       apiRefs(apiPost("/agent/apply/review")),
			},
			{
				Name:       "AgentApplyAdd",
				Title:      "menu.route.agentApplyAdd",
				MenuType:   menuTypeButton,
				Permission: "agent:apply:add",
				ParentName: "AgentApply",
				Sort:       252,
				Apis:       apiRefs(apiPost("/agent/apply/add")),
			},

			// 财务中心
			{
				Name:     "FinanceCenter",
				Title:    "menu.route.financeCenter",
				MenuType: menuTypeDir,
				Path:     "/finance",
				Sort:     40,
			},
			{
				Name:       "FinanceDepositAudit",
				Title:      "menu.route.financeDepositAudit",
				MenuType:   menuTypeMenu,
				Path:       "/finance/deposit-audit",
				Component:  "finance/depositAudit/index",
				ParentName: "FinanceCenter",
				Sort:       41,
				Apis:       apiRefs(apiPost("/finance/deposit-order/list")),
			},
			{
				Name:       "FinanceMemberDepositAuditList",
				Title:      "menu.route.financeMemberDepositAuditList",
				MenuType:   menuTypeButton,
				Permission: "finance:member-deposit-audit:list",
				ParentName: "FinanceDepositAudit",
				Sort:       411,
				Apis:       apiRefs(apiPost("/finance/deposit-order/list")),
			},
			{
				Name:       "FinanceSimulatedTurnoverList",
				Title:      "menu.route.financeSimulatedTurnoverList",
				MenuType:   menuTypeButton,
				Permission: "finance:simulated-turnover:list",
				ParentName: "FinanceDepositAudit",
				Sort:       412,
				Apis:       apiRefs(apiPost("/finance/turnover/list")),
			},
			{
				Name:       "FinanceDepositOrderClaim",
				Title:      "menu.route.FinanceDepositOrderClaim",
				MenuType:   menuTypeButton,
				Permission: "finance:deposit-order:claim",
				ParentName: "FinanceDepositAudit",
				Sort:       413,
				Apis:       apiRefs(apiPost("/finance/deposit-order/claim")),
			},
			{
				Name:       "FinanceDepositOrderRelease",
				Title:      "menu.route.FinanceDepositOrderRelease",
				MenuType:   menuTypeButton,
				Permission: "finance:deposit-order:release",
				ParentName: "FinanceDepositAudit",
				Sort:       414,
				Apis:       apiRefs(apiPost("/finance/deposit-order/release")),
			},
			{
				Name:       "FinanceDepositOrderApprove",
				Title:      "menu.route.FinanceDepositOrderApprove",
				MenuType:   menuTypeButton,
				Permission: "finance:deposit-order:approve",
				ParentName: "FinanceDepositAudit",
				Sort:       415,
				Apis:       apiRefs(apiPost("/finance/deposit-order/approve")),
			},
			{
				Name:       "FinanceDepositOrderReject",
				Title:      "menu.route.FinanceDepositOrderReject",
				MenuType:   menuTypeButton,
				Permission: "finance:deposit-order:reject",
				ParentName: "FinanceDepositAudit",
				Sort:       416,
				Apis:       apiRefs(apiPost("/finance/deposit-order/reject")),
			},
			{
				Name:       "FinanceDepositOrderFreeze",
				Title:      "menu.route.FinanceDepositOrderFreeze",
				MenuType:   menuTypeButton,
				Permission: "finance:deposit-order:freeze",
				ParentName: "FinanceDepositAudit",
				Sort:       417,
				Apis:       apiRefs(apiPost("/finance/deposit-order/freeze")),
			},
			{
				Name:       "FinanceDepositOrderUnfreeze",
				Title:      "menu.route.FinanceDepositOrderUnfreeze",
				MenuType:   menuTypeButton,
				Permission: "finance:deposit-order:unfreeze",
				ParentName: "FinanceDepositAudit",
				Sort:       418,
				Apis:       apiRefs(apiPost("/finance/deposit-order/unfreeze")),
			},
			{
				Name:       "FinanceDepositOrderAdd",
				Title:      "menu.route.financeDepositOrderAdd",
				MenuType:   menuTypeButton,
				Permission: "finance:deposit-order:add",
				ParentName: "FinanceDepositAudit",
				Sort:       419,
				Apis:       apiRefs(apiPost("/finance/deposit-order/add")),
			},
			{
				Name:       "FinanceTurnoverAdd",
				Title:      "menu.route.financeTurnoverAdd",
				MenuType:   menuTypeButton,
				Permission: "finance:turnover:add",
				ParentName: "FinanceDepositAudit",
				Sort:       420,
				Apis:       apiRefs(apiPost("/finance/turnover/add")),
			},
			{
				Name:       "FinanceDepositManage",
				Title:      "menu.route.financeDepositManage",
				MenuType:   menuTypeMenu,
				Path:       "/finance/deposit-manage",
				Component:  "finance/depositManage/index",
				ParentName: "FinanceCenter",
				Sort:       42,
				Apis:       apiRefs(apiPost("/finance/deposit-order/list")),
			},
			{
				Name:       "FinanceDepositOrderExport",
				Title:      "menu.route.financeDepositOrderManage",
				MenuType:   menuTypeButton,
				Permission: "finance:deposit-order:export",
				ParentName: "FinanceDepositManage",
				Sort:       422,
				Apis:       apiRefs(apiPost("/finance/deposit-order/export")),
			},
			{
				Name:       "FinanceMemberWalletLedger",
				Title:      "menu.route.financeMemberWalletLedger",
				MenuType:   menuTypeMenu,
				Path:       "/finance/member-wallet-ledger",
				Component:  "finance/memberWalletLedger/index",
				ParentName: "FinanceCenter",
				Sort:       43,
				Apis:       apiRefs(apiGet("/member/wallet/ledger/list")),
			},

			// 优惠中心
			{
				Name:     "PromoCenter",
				Title:    "menu.route.promoCenter",
				MenuType: menuTypeDir,
				Path:     "/promo",
				Sort:     30,
			},
			{
				Name:       "ActivityCenter",
				Title:      "menu.route.activityCenter",
				MenuType:   menuTypeMenu,
				Path:       "/activity",
				Component:  "activity/index",
				ParentName: "PromoCenter",
				Sort:       31,
				Apis: apiRefs(
					apiGet("/activity/list"),
					apiGet("/activity/detail"),
					apiGet("/activity/stats/list"),
					apiGet("/activity/enum-params"),
					apiGet("/activity/order/list"),
					apiGet("/activity/order/detail"),
					apiGet("/activity/checkin/records"),
					apiGet("/member/fixed-level/list"),
					apiGet("/member/auto-level/list"),
				),
			},
			{
				Name:       "TaskCenter",
				Title:      "menu.route.taskCenter",
				MenuType:   menuTypeMenu,
				Path:       "/task",
				Component:  "task/index",
				ParentName: "PromoCenter",
				Sort:       32,
				Apis: apiRefs(
					apiGet("/task/config/list"),
					apiGet("/task/reward/list"),
					apiGet("/task/global-config/list"),
				),
			},

			// 活动中心按钮权限：创建、编辑按钮同时需要图片上传
			{
				Name:       "ActivityCreate",
				Title:      "menu.route.activityCreate",
				MenuType:   menuTypeButton,
				Permission: "activity:create",
				ParentName: "ActivityCenter",
				Sort:       311,
				Apis:       apiRefs(apiPost("/activity/create"), apiGet("/member/vip/level/list"), apiPost("/resource/upload")),
			},
			{
				Name:       "ActivityUpdate",
				Title:      "menu.route.activityUpdate",
				MenuType:   menuTypeButton,
				Permission: "activity:update",
				ParentName: "ActivityCenter",
				Sort:       312,
				Apis:       apiRefs(apiPost("/activity/update"), apiGet("/member/vip/level/list"), apiPost("/resource/upload")),
			},
			{
				Name:       "ActivityAutoAuditUpdate",
				Title:      "menu.route.activityAutoAuditUpdate",
				MenuType:   menuTypeButton,
				Permission: "activity:auto-audit:update",
				ParentName: "ActivityCenter",
				Sort:       313,
				Apis:       apiRefs(apiPost("/activity/update-auto-audit")),
			},
			{
				Name:       "ActivityClose",
				Title:      "menu.route.activityClose",
				MenuType:   menuTypeButton,
				Permission: "activity:close",
				ParentName: "ActivityCenter",
				Sort:       314,
				Apis:       apiRefs(apiPost("/activity/close")),
			},
			{
				Name:       "ActivityPublish",
				Title:      "menu.route.activityPublish",
				MenuType:   menuTypeButton,
				Permission: "activity:publish",
				ParentName: "ActivityCenter",
				Sort:       315,
				Apis:       apiRefs(apiPost("/activity/publish")),
			},
			{
				Name:       "ActivityParticipate",
				Title:      "menu.route.activityParticipate",
				MenuType:   menuTypeButton,
				Permission: "activity:participate",
				ParentName: "ActivityCenter",
				Sort:       316,
				Apis:       apiRefs(apiPost("/activity/participate")),
			},
			{
				Name:       "ActivityOrderAuditList",
				Title:      "menu.route.activityOrderAuditList",
				MenuType:   menuTypeButton,
				Permission: "activity:order-audit:list",
				ParentName: "ActivityCenter",
				Sort:       317,
				Apis:       apiRefs(apiGet("/activity/order/audit/list")),
			},
			{
				Name:       "ActivityOrderAudit",
				Title:      "menu.route.activityOrderAudit",
				MenuType:   menuTypeButton,
				Permission: "activity:order:audit",
				ParentName: "ActivityCenter",
				Sort:       318,
				Apis:       apiRefs(apiPost("/activity/order/audit")),
			},
			{
				Name:       "ActivityOrderClaim",
				Title:      "menu.route.activityOrderClaim",
				MenuType:   menuTypeButton,
				Permission: "activity:order:claim",
				ParentName: "ActivityCenter",
				Sort:       319,
				Apis:       apiRefs(apiPost("/activity/order/claim")),
			},
			{
				Name:       "ActivityCheckin",
				Title:      "menu.route.activityCheckinAction",
				MenuType:   menuTypeButton,
				Permission: "activity:checkin",
				ParentName: "ActivityCenter",
				Sort:       320,
				Apis:       apiRefs(apiPost("/activity/checkin")),
			},

			// 任务中心按钮权限
			{
				Name:       "TaskConfigUpdate",
				Title:      "menu.route.taskConfigUpdate",
				MenuType:   menuTypeButton,
				Permission: "task:config:update",
				ParentName: "TaskCenter",
				Sort:       321,
				Apis:       apiRefs(apiPost("/task/config/update")),
			},
			{
				Name:       "TaskRewardUpdateStatus",
				Title:      "menu.route.taskRewardUpdateStatus",
				MenuType:   menuTypeButton,
				Permission: "task:reward:update-status",
				ParentName: "TaskCenter",
				Sort:       322,
				Apis:       apiRefs(apiPost("/task/reward/update-status")),
			},
			{
				Name:       "TaskGlobalConfigUpdate",
				Title:      "menu.route.taskGlobalConfigUpdate",
				MenuType:   menuTypeButton,
				Permission: "task:global-config:update",
				ParentName: "TaskCenter",
				Sort:       323,
				Apis:       apiRefs(apiPost("/task/global-config/update")),
			},
		},
		Apis: []*coreclient.CreateApiReq{
			// 初始化 API
			// 代理页面通用前置检查，所有登录管理员必选。
			{Path: "/init/status", Method: http.MethodGet, Description: "api.initStatus", ApiGroup: "api.group.public", IsRequired: 1, ServiceName: serviceName},
			// 代理 API
			{Path: "/agent/list", Method: http.MethodPost, Description: "api.agentList", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/create", Method: http.MethodPost, Description: "api.agentCreate", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/search", Method: http.MethodPost, Description: "api.agentSearch", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/operator/list", Method: http.MethodGet, Description: "api.agentOperatorList", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/level/list", Method: http.MethodGet, Description: "api.agentLevelList", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/level/update", Method: http.MethodPost, Description: "api.agentLevelUpdate", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/config", Method: http.MethodGet, Description: "api.agentConfigGet", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/config/update", Method: http.MethodPost, Description: "api.agentConfigUpdate", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/line/defaults", Method: http.MethodGet, Description: "api.agentLineDefaults", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/tree/node", Method: http.MethodGet, Description: "api.agentTreeNode", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/tree/ancestors", Method: http.MethodGet, Description: "api.agentTreeAncestors", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/apply/list", Method: http.MethodPost, Description: "api.agentApplyList", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/apply/review", Method: http.MethodPost, Description: "api.agentApplyReview", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/apply/add", Method: http.MethodPost, Description: "api.agentApplyAdd", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/profile", Method: http.MethodGet, Description: "api.agentProfileGet", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/password/reset", Method: http.MethodPost, Description: "api.agentPasswordReset", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/withdraw-password/reset", Method: http.MethodPost, Description: "api.agentWithdrawPasswordReset", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/share-rate/update", Method: http.MethodPost, Description: "api.agentShareRateUpdate", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/payout-restricted/update", Method: http.MethodPost, Description: "api.agentPayoutUpdate", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/status/update", Method: http.MethodPost, Description: "api.agentStatusUpdate", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/remark/update", Method: http.MethodPost, Description: "api.agentRemarkUpdate", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/profile/update", Method: http.MethodPost, Description: "api.agentProfileUpdate", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/op-logs", Method: http.MethodGet, Description: "api.agentOpLogs", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/login-log/list", Method: http.MethodPost, Description: "api.agentLoginLogList", ApiGroup: "api.group.agent", ServiceName: serviceName},
			{Path: "/agent/login-log/associations", Method: http.MethodPost, Description: "api.agentLoginAssociations", ApiGroup: "api.group.agent", ServiceName: serviceName},

			// 财务中心
			{Path: "/finance/deposit-order/add", Method: http.MethodPost, Description: "api.financeDepositOrderAdd", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/deposit-order/list", Method: http.MethodPost, Description: "api.financeDepositOrderList", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/deposit-order/claim", Method: http.MethodPost, Description: "api.financeDepositOrderClaim", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/deposit-order/release", Method: http.MethodPost, Description: "api.financeDepositOrderRelease", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/deposit-order/approve", Method: http.MethodPost, Description: "api.financeDepositOrderApprove", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/deposit-order/reject", Method: http.MethodPost, Description: "api.financeDepositOrderReject", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/deposit-order/freeze", Method: http.MethodPost, Description: "api.financeDepositOrderFreeze", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/deposit-order/unfreeze", Method: http.MethodPost, Description: "api.financeDepositOrderUnfreeze", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/deposit-order/export", Method: http.MethodPost, Description: "api.financeDepositOrderExport", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/turnover/add", Method: http.MethodPost, Description: "api.financeTurnoverAdd", ApiGroup: "api.group.finance", ServiceName: serviceName},
			{Path: "/finance/turnover/list", Method: http.MethodPost, Description: "api.financeTurnoverList", ApiGroup: "api.group.finance", ServiceName: serviceName},

			// Independent member CSV export permission.
			{Path: "/member/export/v2", Method: http.MethodPost, Description: "api.memberExport", ApiGroup: "api.group.member", ServiceName: serviceName},
			// 会员管理 API
			{Path: "/member/list", Method: http.MethodGet, Description: "api.memberList", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/create", Method: http.MethodPost, Description: "api.memberCreate", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/batch/create", Method: http.MethodPost, Description: "api.memberBatchCreate", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/detail", Method: http.MethodGet, Description: "api.memberDetail", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/search/code", Method: http.MethodGet, Description: "api.memberSearchByCode", ApiGroup: "api.group.member", ServiceName: serviceName},

			{Path: "/member/level/auto/update", Method: http.MethodPost, Description: "api.memberAutoLevelUpdate", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/level/fixed/update", Method: http.MethodPost, Description: "api.memberFixedLevelsUpdate", ApiGroup: "api.group.member", ServiceName: serviceName},

			{Path: "/member/status/update", Method: http.MethodPost, Description: "api.memberUpdateStatus", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/password/reset", Method: http.MethodPost, Description: "api.memberResetLoginPassword", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/auth/errors/reset", Method: http.MethodPost, Description: "api.memberResetAuthErrors", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/contact/binding-codes/list", Method: http.MethodGet, Description: "api.memberContactBindingCodeList", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/contact/binding-codes/send", Method: http.MethodPost, Description: "api.memberContactBindingCodeSend", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/contact/update", Method: http.MethodPost, Description: "api.memberUpdateContact", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/images", Method: http.MethodGet, Description: "api.memberListImages", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/remark/update", Method: http.MethodPost, Description: "api.memberUpdateRemark", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/chat/update", Method: http.MethodPost, Description: "api.memberUpdateChat", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/betting/update", Method: http.MethodPost, Description: "api.memberUpdateBetting", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/withdrawal/update", Method: http.MethodPost, Description: "api.memberUpdateWithdrawal", ApiGroup: "api.group.member", ServiceName: serviceName},

			// 会员钱包 API
			{Path: "/member/wallet/ledger/list", Method: http.MethodGet, Description: "api.memberWalletLedgerList", ApiGroup: "api.group.member", ServiceName: serviceName},

			// 会员自动层级 API
			{Path: "/member/auto-level/list", Method: http.MethodGet, Description: "api.memberAutoLevelList", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/auto-level/create", Method: http.MethodPost, Description: "api.memberAutoLevelCreate", ApiGroup: "api.group.member", ServiceName: serviceName},

			// 会员固定层级 API
			{Path: "/member/fixed-level/list", Method: http.MethodGet, Description: "api.memberFixedLevelList", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/fixed-level/create", Method: http.MethodPost, Description: "api.memberFixedLevelCreate", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/fixed-level/update", Method: http.MethodPost, Description: "api.memberFixedLevelUpdate", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/fixed-level/delete", Method: http.MethodPost, Description: "api.memberFixedLevelDelete", ApiGroup: "api.group.member", ServiceName: serviceName},

			// VIP 基础配置 API
			{Path: "/member/vip/config", Method: http.MethodGet, Description: "api.memberVipConfigGet", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/vip/config/update", Method: http.MethodPost, Description: "api.memberVipConfigUpdate", ApiGroup: "api.group.member", ServiceName: serviceName},

			// VIP 等级 API
			{Path: "/member/vip/level/list", Method: http.MethodGet, Description: "api.memberVipLevelList", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/vip/level/detail", Method: http.MethodGet, Description: "api.memberVipLevelGet", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/vip/level/create", Method: http.MethodPost, Description: "api.memberVipLevelCreate", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/vip/level/update", Method: http.MethodPost, Description: "api.memberVipLevelUpdate", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/vip/level/delete", Method: http.MethodPost, Description: "api.memberVipLevelDelete", ApiGroup: "api.group.member", ServiceName: serviceName},

			// 站点配置接口按当前登录分站授权，公开域名识别接口不登记权限。
			{
				Path:        "/operator/info",         // 查询本站完整配置。
				Method:      http.MethodGet,           // 只读请求。
				Description: "api.operatorSiteInfo",   // 接口名称翻译键。
				ApiGroup:    "api.group.operatorSite", // 网站管理分组。
				ServiceName: serviceName,              // 分站管理员API。
			},
			{
				Path:        "/operator/settings",           // 保存本站九项设置。
				Method:      http.MethodPut,                 // 完整保存请求。
				Description: "api.operatorSiteSettingsSave", // 接口名称翻译键。
				ApiGroup:    "api.group.operatorSite",       // 网站管理分组。
				ServiceName: serviceName,                    // 分站管理员API。
			},
			{
				Path:        "/operator/regions",             // 保存经营地区完整勾选。
				Method:      http.MethodPut,                  // 完整保存请求。
				Description: "api.operatorSiteRegionsUpdate", // 接口名称翻译键。
				ApiGroup:    "api.group.operatorSite",        // 网站管理分组。
				ServiceName: serviceName,                     // 分站管理员API。
			},
			{
				Path:        "/operator/languages",             // 保存开放语言完整勾选。
				Method:      http.MethodPut,                    // 完整保存请求。
				Description: "api.operatorSiteLanguagesUpdate", // 接口名称翻译键。
				ApiGroup:    "api.group.operatorSite",          // 网站管理分组。
				ServiceName: serviceName,                       // 分站管理员API。
			},
			// 本站图片统一上传 API
			{
				Path:        "/resource/upload",   // 本站图片上传，不保存配置。
				Method:      http.MethodPost,      // multipart 单文件上传。
				Description: "api.resourceUpload", // 上传接口多语言名称。
				ApiGroup:    "resource",           // 统一图片素材接口目录。
				ServiceName: serviceName,          // 分站后台 API 服务。
			},
			// VIP 图标查询、保存和恢复 API
			{Path: "/member/vip/icon/list", Method: http.MethodGet, Description: "api.memberVipIconList", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/vip/icon/update", Method: http.MethodPost, Description: "api.memberVipIconUpdate", ApiGroup: "api.group.member", ServiceName: serviceName},
			{Path: "/member/vip/icon/reset", Method: http.MethodPost, Description: "api.memberVipIconReset", ApiGroup: "api.group.member", ServiceName: serviceName},

			// 活动管理 API
			{Path: "/activity/create", Method: http.MethodPost, Description: "api.activityCreate", ApiGroup: "api.group.activity", ServiceName: serviceName},
			{Path: "/activity/update", Method: http.MethodPost, Description: "api.activityUpdate", ApiGroup: "api.group.activity", ServiceName: serviceName},
			{Path: "/activity/update-auto-audit", Method: http.MethodPost, Description: "api.activityUpdateAutoAudit", ApiGroup: "api.group.activity", ServiceName: serviceName},
			{Path: "/activity/detail", Method: http.MethodGet, Description: "api.activityDetail", ApiGroup: "api.group.activity", ServiceName: serviceName},
			{Path: "/activity/list", Method: http.MethodGet, Description: "api.activityList", ApiGroup: "api.group.activity", ServiceName: serviceName},
			{Path: "/activity/stats/list", Method: http.MethodGet, Description: "api.activityStatsList", ApiGroup: "api.group.activity", ServiceName: serviceName},
			{Path: "/activity/close", Method: http.MethodPost, Description: "api.activityClose", ApiGroup: "api.group.activity", ServiceName: serviceName},
			{Path: "/activity/publish", Method: http.MethodPost, Description: "api.activityPublish", ApiGroup: "api.group.activity", ServiceName: serviceName},
			{Path: "/activity/enum-params", Method: http.MethodGet, Description: "api.activityEnumParams", ApiGroup: "api.group.activity", ServiceName: serviceName},
			{Path: "/activity/participate", Method: http.MethodPost, Description: "api.activityParticipate", ApiGroup: "api.group.activity", ServiceName: serviceName},

			// 活动订单 API
			{Path: "/activity/order/list", Method: http.MethodGet, Description: "api.activityOrderList", ApiGroup: "api.group.activityOrder", ServiceName: serviceName},
			{Path: "/activity/order/audit/list", Method: http.MethodGet, Description: "api.activityOrderAuditList", ApiGroup: "api.group.activityOrder", ServiceName: serviceName},
			{Path: "/activity/order/audit", Method: http.MethodPost, Description: "api.activityOrderAudit", ApiGroup: "api.group.activityOrder", ServiceName: serviceName},
			{Path: "/activity/order/claim", Method: http.MethodPost, Description: "api.activityOrderClaim", ApiGroup: "api.group.activityOrder", ServiceName: serviceName},
			{Path: "/activity/order/detail", Method: http.MethodGet, Description: "api.activityOrderDetail", ApiGroup: "api.group.activityOrder", ServiceName: serviceName},

			// 签到记录 API
			{Path: "/activity/checkin/records", Method: http.MethodGet, Description: "api.activityCheckinRecords", ApiGroup: "api.group.activityCheckin", ServiceName: serviceName},
			{Path: "/activity/checkin", Method: http.MethodPost, Description: "api.activityCheckin", ApiGroup: "api.group.activityCheckin", ServiceName: serviceName},

			// 任务管理 API
			{Path: "/task/config/list", Method: http.MethodGet, Description: "api.taskConfigList", ApiGroup: "api.group.task", ServiceName: serviceName},
			{Path: "/task/config/update", Method: http.MethodPost, Description: "api.taskConfigUpdate", ApiGroup: "api.group.task", ServiceName: serviceName},
			{Path: "/task/reward/list", Method: http.MethodGet, Description: "api.taskRewardList", ApiGroup: "api.group.task", ServiceName: serviceName},
			{Path: "/task/reward/update-status", Method: http.MethodPost, Description: "api.taskRewardUpdateStatus", ApiGroup: "api.group.task", ServiceName: serviceName},
			{Path: "/task/global-config/list", Method: http.MethodGet, Description: "api.taskGlobalConfigList", ApiGroup: "api.group.task", ServiceName: serviceName},
			{Path: "/task/global-config/update", Method: http.MethodPost, Description: "api.taskGlobalConfigUpdate", ApiGroup: "api.group.task", ServiceName: serviceName},
		},
		I18N: i18nSeeds(code),
	}
}

// apiRef 菜单关联接口，按 method + path 与 Apis 清单中的接口匹配。
func apiRef(method, path string) *coreclient.ApiRef {
	return &coreclient.ApiRef{Method: method, Path: path}
}

func apiGet(path string) *coreclient.ApiRef  { return apiRef(http.MethodGet, path) }
func apiPost(path string) *coreclient.ApiRef { return apiRef(http.MethodPost, path) }
func apiPut(path string) *coreclient.ApiRef  { return apiRef(http.MethodPut, path) }

// apiRefs 组装菜单关联接口列表。
func apiRefs(refs ...*coreclient.ApiRef) []*coreclient.ApiRef { return refs }
