// 本文件负责代理业务的审计描述。
package description

import (
	"fmt"

	"oa.98ent.com/p9/common/audit"
)

// describeAgentAction 按代理动作生成对应的文案。
func describeAgentAction(event Event, actor string) string {
	id := event.Target.ID
	target := describeTarget(Target{Type: audit.TargetAgent, ID: id})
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

// describeAgentCredentialChange 根据凭据状态生成代理密码操作说明。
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
