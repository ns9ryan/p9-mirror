// 本文件负责后台用户及系统配置的审计描述。
package description

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/log-center/internal/nums"
)

var coreDescriptionResources = map[string]descriptionResource{
	audit.TargetAdminUser: {
		label: "用户",
		fieldLabels: map[string]string{
			"displayName": "显示名称", "mobile": "手机号", "email": "邮箱",
			"status": "状态", "whitelistEnabled": "IP 白名单状态",
		},
		privateFields: descriptionPrivateFields{key: "_changedFields", fields: []string{"mobile", "email"}},
		numberLabels: map[string]map[json.Number]string{
			"status": enumLabels(map[nums.AdminUserStatus]string{
				nums.AdminUserEnabled:  "启用",
				nums.AdminUserDisabled: "停用",
			}),
			"whitelistEnabled": enumLabels(map[nums.IPWhitelistStatus]string{
				nums.IPWhitelistDisabled: "关闭",
				nums.IPWhitelistEnabled:  "开启",
			}),
		},
	},
	"user": {
		label: "用户",
	},
	audit.TargetRole: {
		label:       "角色",
		fieldLabels: map[string]string{"roleName": "名称", "description": "描述", "status": "状态", "sortNo": "排序"},
		numberLabels: map[string]map[json.Number]string{
			"status": enumLabels(map[nums.RoleStatus]string{
				nums.RoleEnabled:  "启用",
				nums.RoleDisabled: "停用",
			}),
		},
	},
	audit.TargetMenu: {
		label: "菜单",
		fieldLabels: map[string]string{
			"title": "标题", "name": "路由名称", "parentId": "父菜单 ID",
			"menuType": "类型", "path": "路由路径", "component": "组件",
			"redirect": "重定向路径", "icon": "图标", "permission": "权限标识",
			"hideMenu": "隐藏状态", "sort": "排序", "disabled": "停用状态",
		},
	},
	audit.TargetAPI: {
		label: "API",
		fieldLabels: map[string]string{
			"description": "描述", "apiGroup": "分组", "method": "请求方法",
			"path": "请求路径", "isRequired": "必选状态", "serviceName": "服务名称",
		},
	},
	"i18n_entry": {
		label:       "翻译词条",
		fieldLabels: map[string]string{"transKey": "翻译键", "value": "翻译内容", "i18nGroup": "分组", "i18nCode": "词条范围", "lang": "语言"},
	},
	"i18n_lang": {
		label:       "语言",
		fieldLabels: map[string]string{"name": "名称", "lang": "语言编码", "i18nKey": "翻译键", "disabled": "状态", "sortNo": "排序"},
		numberLabels: map[string]map[json.Number]string{
			"disabled": enumLabels(map[nums.LanguageDisabledFlag]string{
				nums.LanguageEnabled:  "启用",
				nums.LanguageDisabled: "停用",
			}),
		},
	},
}

var coreDescriptionNameFields = map[string][]string{
	audit.TargetAdminUser: {"username"},
	"user":                {"username"},
	audit.TargetRole:      {"roleName"},
	audit.TargetMenu:      {"title", "name"},
	audit.TargetAPI:       {"endpoint"},
	"i18n_entry":          {"transKey"},
	"i18n_lang":           {"name", "lang"},
}

type coreUpdateRule struct {
	actionLabel     string
	collectionField string
	collectionLabel string
}

var coreUpdateRules = map[string]coreUpdateRule{
	"menu.update":              {actionLabel: "更新"},
	"api.update":               {actionLabel: "更新"},
	"role.update":              {actionLabel: "更新角色"},
	"user.update":              {actionLabel: "更新用户"},
	"user.roles.update":        {actionLabel: "更新用户角色", collectionField: "items", collectionLabel: "角色"},
	"user.ip-whitelist.update": {actionLabel: "更新用户 IP 白名单", collectionField: "whitelist", collectionLabel: "IP 白名单条目"},
	"authority.menu.update":    {actionLabel: "更新角色菜单权限", collectionField: "items", collectionLabel: "菜单权限"},
	"authority.api.update":     {actionLabel: "更新角色 API 权限", collectionField: "items", collectionLabel: "API 权限"},
	"i18n.update":              {actionLabel: "更新翻译词条"},
	"i18n.update-by-key":       {actionLabel: "按键更新翻译词条"},
	"i18n.lang.update":         {actionLabel: "更新语言"},
	"i18n.lang.reorder":        {actionLabel: "调整语言顺序"},
}

// describeCoreAction 生成后台配置、用户和权限类操作的描述。
func describeCoreAction(event Event, actor string) string {
	switch event.Source {
	case "operator-core-rpc", "platform-core-rpc":
	default:
		return ""
	}
	if event.Target == nil || event.Target.ID == "" {
		return ""
	}
	before, after := decodeSnapshot(event.BeforeSnapshot), decodeSnapshot(event.AfterSnapshot)
	rule, update := coreUpdateRules[event.ActionKey]
	snapshot := after
	if update || strings.HasSuffix(event.ActionKey, ".delete") {
		snapshot = before
	}
	name := coreSnapshotName(event.Target.Type, snapshot)
	if name == "" && update {
		name = coreSnapshotName(event.Target.Type, after)
	}
	if name == "" {
		return ""
	}
	label := resourceLabel(event.Target.Type)
	switch {
	case strings.HasSuffix(event.ActionKey, ".create"):
		return fmt.Sprintf("%s 新增了%s %s。", actor, label, name)
	case strings.HasSuffix(event.ActionKey, ".delete"):
		return fmt.Sprintf("%s 删除了%s %s。", actor, label, name)
	case update:
		target := label + "-" + name
		description := describeUpdatedFields(event, actor, target, true)
		if rule.collectionField != "" {
			oldItems := snapshotCollection(before[rule.collectionField])
			newItems := snapshotCollection(after[rule.collectionField])
			if oldItems != nil && newItems != nil {
				description += describeCollection(actor, target, rule.collectionLabel, oldItems, newItems, "新增了", "移除了")
			}
		}
		if event.ActionKey == "i18n.update-by-key" {
			description += describeTranslationChanges(actor, target, before, after)
		}
		if description != "" {
			return description
		}
		if rule.actionLabel == "更新" {
			return fmt.Sprintf("%s 执行了%s的更新。", actor, target)
		}
		return fmt.Sprintf("%s 执行了%s，目标为%s。", actor, rule.actionLabel, target)
	case (event.Target.Type == audit.TargetAdminUser || event.Target.Type == "user") && event.ActionName != "":
		return fmt.Sprintf("%s 执行了%s，目标为%s-%s。", actor, event.ActionName, label, name)
	}
	return ""
}

// coreSnapshotName 从快照提取后台资源的可读名称。
func coreSnapshotName(targetType string, snapshot map[string]any) string {
	for _, field := range coreDescriptionNameFields[targetType] {
		value, _ := snapshot[field].(string)
		if name := strings.TrimSpace(value); name != "" {
			return name
		}
	}
	return ""
}

// describeTranslationChanges 逐项比较前后翻译内容并生成描述。
func describeTranslationChanges(actor, target string, before, after map[string]any) string {
	oldValues, _ := before["translations"].(map[string]any)
	newValues, _ := after["translations"].(map[string]any)
	var keys []string
	for key, value := range newValues {
		if old, exists := oldValues[key]; exists && !reflect.DeepEqual(old, value) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var description strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&description, "%s 的翻译内容（%s）被 %s 由%s修改为%s。", target, key, actor,
			snapshotValue(oldValues, "i18n_entry", key), snapshotValue(newValues, "i18n_entry", key))
	}
	return description.String()
}
