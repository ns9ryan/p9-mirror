// 本文件负责会员业务的审计描述。
package description

import (
	"encoding/json"
	"fmt"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/log-center/internal/nums"
)

// describeMemberAction 生成会员密码、验证码和等级等动作的文案。
func describeMemberAction(event Event, actor string) string {
	switch event.ActionKey {
	case "member.password.reset":
		if event.Target.Type == audit.TargetMember {
			return fmt.Sprintf("%s 重置了%s的登录密码。", actor, describeTarget(*event.Target))
		}
	case "member.contact.binding-codes.send":
		if event.Target.Type == audit.TargetMember {
			return fmt.Sprintf("%s 向%s发送了联系方式验证码。", actor, describeTarget(*event.Target))
		}
	case "member.vip.level.create":
		if event.Target.Type == audit.TargetMemberVIPLevel {
			if level, ok := snapshotInt(event.AfterSnapshot, "level"); ok && level >= 0 {
				return fmt.Sprintf("%s 新增了 VIP 等级 %d。", actor, level)
			}
		}
	}
	return ""
}

// describeHistoricalMemberRule 用兼容规则生成历史会员事件的描述。
func describeHistoricalMemberRule(event Event, actor string) (string, bool) {
	rule, ok := memberHistoricalDescriptionRules[event.ActionKey]
	if !ok {
		return "", false
	}
	if event.ActionKey == "member.create" {
		// Historical creation text prefers the member code in the snapshot.
		// Without a snapshot code the normal create branch uses the stored target.
		event.Target = nil
	}
	return rule.render(event, actor)
}

var memberSwitchDescriptionLabels = map[string]map[bool]string{
	"chat_disabled":       {false: "允许发言", true: "禁言"},
	"betting_disabled":    {false: "关闭", true: "开启"},
	"withdrawal_disabled": {false: "关闭", true: "开启"},
}

// describeMemberAuthErrorReset 根据原计数和最终状态描述会员认证错误次数重置。
func describeMemberAuthErrorReset(event Event, actor, target string) string {
	before, after := decodeSnapshot(event.BeforeSnapshot), decodeSnapshot(event.AfterSnapshot)
	for _, field := range []string{
		"sms_code_error_count", "email_code_error_count",
		"login_password_error_count", "withdrawal_password_error_count",
	} {
		current, ok := snapshotNumber(after[field])
		if !ok || current != 0 {
			continue
		}
		name := snapshotFieldName(audit.TargetMember, field)
		previous, ok := snapshotNumber(before[field])
		if ok && previous > 0 {
			return fmt.Sprintf("%s 的%s被 %s 由%d修改为0。", target, name, actor, previous)
		}
		if ok && previous == 0 {
			return fmt.Sprintf("%s 重置了%s的%s，原计数已为 0。", actor, target, name)
		}
		return fmt.Sprintf("%s 将%s的%s重置为 0。", actor, target, name)
	}
	return fmt.Sprintf("%s 执行了%s的认证错误次数重置。", actor, target)
}

var memberUpdateLabels = map[string]string{
	"member.status.update":      "状态",
	"member.remark.update":      "备注",
	"member.contact.update":     "联系方式",
	"member.chat.update":        "禁言开关",
	"member.betting.update":     "禁止投注开关",
	"member.withdrawal.update":  "禁止提款开关",
	"member.level.auto.update":  "自动层级",
	"member.level.fixed.update": "固定层级",
}

var memberHistoricalDescriptionRules = map[string]descriptionRule{
	"member.batch.create": {
		Kind: "count", ActionLabel: "批量创建会员", Verb: "批量新增了", Object: "会员",
		CountField: "createdCount", Unit: "名", MinCount: 1, MissingCount: "omit",
	},
	"member.export": {
		Kind: "count", ActionLabel: "导出会员", Verb: "导出了", Object: "会员",
		CountField: "exportedCount", Unit: "名", MissingCount: "omit",
	},
	"member.create": {
		Kind: "action", TargetLabel: "会员", TargetFallbackField: "memberCode", Verb: "新增了",
	},
	"member.auth.errors.reset": {
		Kind: "special", Handler: "member_auth_error_reset",
	},
}

var memberDescriptionResources = map[string]descriptionResource{
	audit.TargetMember: {
		label: "会员",
		fieldLabels: map[string]string{
			"status":                          "状态",
			"nickname":                        "昵称",
			"avatarId":                        "头像 ID",
			"avatarFrameId":                   "头像框 ID",
			"remark":                          "备注",
			"realName":                        "真实姓名",
			"identityNumber":                  "证件号码",
			"phone":                           "手机号",
			"email":                           "邮箱",
			"password":                        "密码",
			"betting_disabled":                "禁止投注开关",
			"withdrawal_disabled":             "禁止提款开关",
			"chat_disabled":                   "禁言开关",
			"autoLevelId":                     "自动层级",
			"fixedLevelIds":                   "固定层级",
			"sms_code_error_count":            "短信验证码错误次数",
			"email_code_error_count":          "邮箱验证码错误次数",
			"login_password_error_count":      "登录密码错误次数",
			"withdrawal_password_error_count": "提款密码错误次数",
		},
		numberLabels: map[string]map[json.Number]string{
			"status": enumLabels(map[nums.MemberStatus]string{
				nums.MemberStatusNormal:   "正常",
				nums.MemberStatusFrozen:   "冻结",
				nums.MemberStatusDisabled: "禁用",
			}),
		},
		privateFields: descriptionPrivateFields{
			key:    "_changedFields",
			fields: []string{"remark", "realName", "identityNumber", "phone", "email"},
		},
	},
	audit.TargetMemberVIPLevel: {
		label: "VIP 等级",
	},
	audit.TargetMemberVIPConfig: {
		label: "VIP 配置",
	},
	audit.TargetMemberVIPIconGroup: {
		label: "VIP 图标组",
	},
	audit.TargetMemberAutoLevel: {
		label: "会员自动层级",
	},
	audit.TargetMemberFixedLevel: {
		label: "会员固定层级",
	},
}
