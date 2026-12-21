package query

import (
	"encoding/json"
	"fmt"
)

func describeAgentAction(event Event, actor string) string {
	id := event.Target.ID
	target := describeTarget(Target{Type: "agent", ID: id})
	switch event.ActionKey {
	case "agent.create":
		return fmt.Sprintf("%s 新增了%s。", actor, target)
	case "agent.sub.create":
		return fmt.Sprintf("%s 新增了下级%s。", actor, target)
	case "agent.delete":
		return fmt.Sprintf("%s 删除了%s。", actor, target)
	case "agent.apply.add":
		return fmt.Sprintf("%s 提交了代理申请-%s。", actor, id)
	case "agent.apply.review":
		return fmt.Sprintf("%s 审核了代理申请-%s。", actor, id)
	case "agent.password.reset":
		return describeAgentCredentialChange(event, actor, target, "重置", "登录密码")
	case "agent.password.update":
		return describeAgentCredentialChange(event, actor, target, "修改", "登录密码")
	case "agent.withdraw-password.reset":
		return describeAgentCredentialChange(event, actor, target, "重置", "提现密码")
	case "agent.config.update":
		if description := describeUpdatedFields(event, actor, "站点-"+id+"的代理配置", false); description != "" {
			return description
		}
		return fmt.Sprintf("%s 更新了站点-%s的代理配置。", actor, id)
	}

	return ""
}

func describeAgentCredentialChange(event Event, actor, target, verb, credential string) string {
	description := fmt.Sprintf("%s %s了%s的%s", actor, verb, target, credential)
	before, beforeOK := decodeSnapshot(event.BeforeSnapshot)["credentialConfigured"].(bool)
	after, afterOK := decodeSnapshot(event.AfterSnapshot)["credentialConfigured"].(bool)
	if !beforeOK || !afterOK || !after {
		return description + "。"
	}
	if !before {
		return description + "，由未设置改为已设置。"
	}
	return description + "，由原密码改为新密码。"
}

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
	"agent": {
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
			"status":           {"1": "正常", "2": "冻结", "3": "禁用"},
			"payoutRestricted": {"1": "不限制出款", "2": "限制本人出款", "3": "限制全线出款"},
		},
		hidePrivateValues: true,
	},
	"agent_application": {
		label: "代理申请",
	},
	"agent_level": {
		label: "代理等级",
	},
	"agent_config": {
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
