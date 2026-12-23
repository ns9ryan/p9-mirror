// 本文件定义代理资源字段及兼容文案规则。
package description

import (
	"encoding/json"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/log-center/internal/nums"
)

var agentUpdateLabels = map[string]string{
	"agent.status.update":            "状态",
	"agent.payout-restricted.update": "出款限制",
	"agent.share-rate.update":        "占成比例",
	"agent.remark.update":            "备注",
	"agent.profile.update":           "资料",
}

var agentHistoricalDescriptionRules = map[string]descriptionRule{
	"agent.level.update": {
		Kind: "count", ActionLabel: "批量更新代理等级", Verb: "批量更新了", Object: "代理等级",
		CountField: "updatedCount", Unit: "个", MinCount: 1,
	},
}

var agentDescriptionResources = map[string]descriptionResource{
	audit.TargetAgent: {
		label: "代理",
		fieldLabels: map[string]string{
			"status":           "状态",
			"payoutRestricted": "出款限制",
			"shareRate":        "占成比例",
			"remark":           "备注",
			"avatarUrl":        "头像",
			"nickname":         "昵称",
			"realName":         "真实姓名",
			"mobile":           "手机号",
			"idDocumentNo":     "证件号码",
			"email":            "邮箱",
			"telegram":         "Telegram",
			"facebook":         "Facebook",
			"whatsapp":         "WhatsApp",
			"zalo":             "Zalo",
			"twitter":          "Twitter",
			"line":             "LINE",
		},
		privateFields: descriptionPrivateFields{
			key:    "changedFields",
			fields: []string{"realName", "telegram", "facebook", "whatsapp", "mobile", "idDocumentNo", "zalo", "twitter", "line", "email"},
		},
		numberLabels: map[string]map[json.Number]string{
			"status": enumLabels(map[nums.AgentStatus]string{
				nums.AgentStatusNormal:   "正常",
				nums.AgentStatusFrozen:   "冻结",
				nums.AgentStatusDisabled: "禁用",
			}),
			"payoutRestricted": enumLabels(map[nums.AgentPayoutRestriction]string{
				nums.AgentPayoutUnrestricted: "不限制出款",
				nums.AgentPayoutRestrictSelf: "限制本人出款",
				nums.AgentPayoutRestrictLine: "限制全线出款",
			}),
		},
		hidePrivateValues: true,
	},
	audit.TargetAgentApplication: {
		label: "代理申请",
	},
	audit.TargetAgentLevel: {
		label: "代理等级",
	},
	audit.TargetAgentConfig: {
		label: "代理配置",
		fieldLabels: map[string]string{
			"maxShareRate":          "最高占成比例",
			"applyMinShareRate":     "申请最低占成比例",
			"applyMaxShareRate":     "申请最高占成比例",
			"cashMaxMemberCount":    "现金代理最大会员数",
			"cashMaxAgentPerIp":     "单 IP 最大现金代理数",
			"cashProductionAgentId": "现金正式线路指定代理",
			"cashDemoAgentId":       "现金试玩线路指定代理",
			"cashTestAgentId":       "现金测试线路指定代理",
			"creditDemoAgentId":     "信用试玩线路指定代理",
			"creditTestAgentId":     "信用测试线路指定代理",
		},
	},
}
