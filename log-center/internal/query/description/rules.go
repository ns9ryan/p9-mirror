// 本文件负责目录定义的审计文案规则。
package description

import (
	"encoding/json"
	"fmt"

	"oa.98ent.com/p9/common/audit"
)

type descriptionRule struct {
	Kind                string `json:"kind"`
	ActionLabel         string `json:"actionLabel"`
	TargetLabel         string `json:"targetLabel"`
	TargetFallbackField string `json:"targetFallbackField"`
	CountField          string `json:"countField"`
	Unit                string `json:"unit"`
	MinCount            int64  `json:"minCount"`
	MissingCount        string `json:"missingCount"`
	Verb                string `json:"verb"`
	Object              string `json:"object"`
	Handler             string `json:"handler"`
}

// describeRule 尝试使用事件保存的目录规则生成审计文案。
func describeRule(event Event, actor string) (string, bool) {
	if event.EventType == "OPERATION" && len(event.DisplayRules) > 0 {
		var rules struct {
			Description descriptionRule `json:"description"`
		}
		if json.Unmarshal(event.DisplayRules, &rules) == nil {
			if description, handled := rules.Description.render(event, actor); handled {
				return description, true
			}
		}
	}
	if rule, ok := agentHistoricalDescriptionRules[event.ActionKey]; ok {
		return rule.render(event, actor)
	}
	return describeHistoricalMemberRule(event, actor)
}

// render 根据规则类型渲染动作、数量或专用业务描述。
func (rule descriptionRule) render(event Event, actor string) (string, bool) {
	switch rule.Kind {
	case "count":
		if rule.CountField == "" || rule.ActionLabel == "" || rule.Unit == "" {
			return "", false
		}
		count, ok := snapshotInt(event.AfterSnapshot, rule.CountField)
		if !ok || count < max(0, rule.MinCount) {
			if rule.MissingCount == "omit" {
				return "", true
			}
			if rule.Verb != "" && rule.Object != "" {
				return fmt.Sprintf("%s %s%s。", actor, rule.Verb, rule.Object), true
			}
			return fmt.Sprintf("%s 执行了%s。", actor, rule.ActionLabel), true
		}
		if rule.Verb != "" && rule.Object != "" {
			return fmt.Sprintf("%s %s %d %s%s。", actor, rule.Verb, count, rule.Unit, rule.Object), true
		}
		return fmt.Sprintf("%s 执行了%s，共 %d %s。", actor, rule.ActionLabel, count, rule.Unit), true
	case "action":
		var targetID string
		if event.Target != nil {
			targetID = event.Target.ID
		}
		if targetID == "" && rule.TargetFallbackField != "" {
			targetID, _ = decodeSnapshot(event.AfterSnapshot)[rule.TargetFallbackField].(string)
		}
		if rule.Verb != "" && rule.TargetLabel != "" && targetID != "" {
			return fmt.Sprintf("%s %s%s %s。", actor, rule.Verb, rule.TargetLabel, targetID), true
		}
	case "special":
		if rule.Handler == "member_auth_error_reset" && event.Target != nil &&
			event.Target.Type == audit.TargetMember && event.Target.ID != "" {
			return describeMemberAuthErrorReset(event, actor, describeTarget(*event.Target)), true
		}
	}
	return "", false
}
