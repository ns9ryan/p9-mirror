package query

import (
	"encoding/json"
	"fmt"
	"strings"
)

func changeDescription(event Event) string {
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

	if event.Source == "operator-activity" {
		if description := describeActivityOperation(event, actor); description != "" {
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
		if event.Target.Type == "agent" {
			return fmt.Sprintf("%s 更新了%s的%s。", actor, target, label)
		}
		return fmt.Sprintf("%s 执行了%s的%s更新。", actor, target, label)
	}
	return describeCatalogAction(event, actor)
}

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

func lookupDescriptionResource(targetType string) descriptionResource {
	if resource, ok := activityDescriptionResources[targetType]; ok {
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

func resourceLabel(targetType string) string {
	if label := lookupDescriptionResource(targetType).label; label != "" {
		return label
	}
	return targetType
}

func describeTarget(target Target) string {
	if target.Type == "agent" {
		// 早期事件以数字 ID 标识代理，沿用兼容账号和历史 ID 的标签。
		return "代理「" + target.ID + "」"
	}
	if label := resourceLabel(target.Type); label != "" {
		return label + "-" + target.ID
	}
	return target.ID
}
