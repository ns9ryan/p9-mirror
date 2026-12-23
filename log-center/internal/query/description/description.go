// 本文件负责审计变更描述及资源显示规则。
package description

import (
	"encoding/json"
	"fmt"
	"strings"

	"oa.98ent.com/p9/common/audit"
)

// Describe 根据成功事件的操作人、目标和快照生成变更描述。
func Describe(event Event) string {
	if event.Status != "SUCCESS" {
		return ""
	}
	actor := event.ActorAccount
	if actor == "" {
		actor = event.ActorID
	}
	if actor == "" {
		return ""
	}

	if description, handled := describeRule(event, actor); handled {
		return description
	}

	targetMissing := event.Target == nil || event.Target.ID == ""
	if targetMissing {
		if event.EventType == "OPERATION" && event.ActionName != "" {
			if count, ok := snapshotInt(event.AfterSnapshot, "affectedCount"); ok && count >= 0 {
				return fmt.Sprintf("%s 执行了%s，共 %d 项。", actor, event.ActionName, count)
			}
		}
		return describeCatalogAction(event, actor)
	}

	if description := describeGameAction(event, actor); description != "" {
		return description
	}
	if event.Source == "operator-activity" {
		if description := describeActivityOperation(event, actor); description != "" {
			return description
		}
		if description := describeTaskOperation(event, actor); description != "" {
			return description
		}
	}
	if description := describeCoreAction(event, actor); description != "" {
		return description
	}
	if description := describeSiteSelection(event, actor); description != "" {
		return description
	}
	target := event.Target.ID
	if description := describeAgentAction(event, actor); description != "" {
		return description
	}
	if description := describeMemberAction(event, actor); description != "" {
		return description
	}
	resource := resourceLabel(event.Target.Type)
	if resource != "" {
		resource += " "
	}
	action := event.ActionKey[strings.LastIndexByte(event.ActionKey, '.')+1:]
	switch action {
	case "create":
		return fmt.Sprintf("%s 新增了%s%s。", actor, resource, target)
	case "delete":
		return fmt.Sprintf("%s 删除了%s%s。", actor, resource, target)
	case "update":
		return describeUpdate(event, actor)
	default:
		return describeCatalogAction(event, actor)
	}
}

// describeUpdate 根据目标类型和前后值生成更新说明。
func describeUpdate(event Event, actor string) string {
	target := describeTarget(*event.Target)
	var label string
	switch event.Target.Type {
	case "member":
		label = memberUpdateLabels[event.ActionKey]
	case "agent":
		label = agentUpdateLabels[event.ActionKey]
	}

	// New catalog actions display only fields known for the resource.
	knownFieldsOnly := label == "" && event.EventType == "OPERATION" && event.ActionName != ""
	if description := describeUpdatedFields(event, actor, target, knownFieldsOnly); description != "" {
		return description
	}
	if label != "" {
		if event.Target.Type == audit.TargetAgent {
			return fmt.Sprintf("%s 更新了%s的%s。", actor, target, label)
		}
		return fmt.Sprintf("%s 执行了%s的%s更新。", actor, target, label)
	}
	return describeCatalogAction(event, actor)
}

// describeCatalogAction 按审计目录动作名及可选目标生成通用说明。
func describeCatalogAction(event Event, actor string) string {
	if event.EventType != "OPERATION" || event.ActionName == "" {
		return ""
	}
	if target := event.Target; target != nil && target.ID != "" {
		return fmt.Sprintf("%s 执行了%s，目标为%s。", actor, event.ActionName, describeTarget(*target))
	}
	return fmt.Sprintf("%s 执行了%s。", actor, event.ActionName)
}

type descriptionResource struct {
	label             string
	fieldLabels       map[string]string
	privateFields     descriptionPrivateFields
	numberLabels      map[string]map[json.Number]string
	hidePrivateValues bool
}

type descriptionPrivateFields struct {
	key    string
	fields []string
}

// lookupDescriptionResource 按目标类型查找文案名称和字段规则。
func lookupDescriptionResource(targetType string) descriptionResource {
	if resource, ok := gameDescriptionResources[targetType]; ok {
		return resource
	}
	if resource, ok := activityDescriptionResources[targetType]; ok {
		return resource
	}
	if resource, ok := taskDescriptionResources[targetType]; ok {
		return resource
	}
	if resource, ok := memberDescriptionResources[targetType]; ok {
		return resource
	}
	if resource, ok := agentDescriptionResources[targetType]; ok {
		return resource
	}
	if targetType == "site" {
		return siteDescriptionResource
	}
	return coreDescriptionResources[targetType]
}

// resourceLabel 取目标资源的显示名称，未知时使用目标类型。
func resourceLabel(targetType string) string {
	if label := lookupDescriptionResource(targetType).label; label != "" {
		return label
	}
	return targetType
}

// describeTarget 用已记录的目标类型和标识格式化文案。
func describeTarget(target Target) string {
	if target.Type == audit.TargetAgent {
		// 早期事件以数字 ID 标识代理，沿用兼容账号和历史 ID 的标签。
		return "代理「" + target.ID + "」"
	}
	if label := resourceLabel(target.Type); label != "" {
		return label + "-" + target.ID
	}
	return target.ID
}
