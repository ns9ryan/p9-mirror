// 本文件负责操作快照比较、字段名称及值的展示。
package description

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"oa.98ent.com/p9/common/audit"
)

// snapshotInt 读取快照中指定字段的整数值。
func snapshotInt(raw json.RawMessage, field string) (int64, bool) {
	return snapshotNumber(decodeSnapshot(raw)[field])
}

// snapshotNumber 将快照值解释为 JSON 数字。
func snapshotNumber(value any) (int64, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	result, err := number.Int64()
	return result, err == nil
}

// describeUpdatedFields 逐字段比较快照并生成更新文案。
func describeUpdatedFields(event Event, actor, target string, knownFieldsOnly bool) string {
	before, after := decodeSnapshot(event.BeforeSnapshot), decodeSnapshot(event.AfterSnapshot)
	targetType := event.Target.Type
	resource := lookupDescriptionResource(targetType)
	privateFieldRule := resource.privateFields
	var fields []string
	for field, oldValue := range before {
		if field == "_display" || field == "_changedFields" || field == privateFieldRule.key {
			continue
		}
		if knownFieldsOnly && resource.fieldLabels[field] == "" {
			continue
		}
		if newValue, exists := after[field]; exists && !reflect.DeepEqual(oldValue, newValue) {
			fields = append(fields, field)
		}
	}
	slices.Sort(fields)

	var description strings.Builder
	for _, field := range fields {
		name := snapshotFieldName(event.Target.Type, field)
		if text, handled := describeGameNestedField(targetType, field, actor, target+"的"+name, before[field], after[field]); handled {
			description.WriteString(text)
			continue
		}
		if !showMemberContactValues(event, field, before[field], after[field]) &&
			(isSensitiveSnapshotField(field) || (resource.hidePrivateValues && slices.Contains(privateFieldRule.fields, field))) {
			fmt.Fprintf(&description, "%s 的%s被 %s 修改了。", target, name, actor)
			continue
		}
		labels := gameUpdateLabels(event.Source, targetType, field, resource.numberLabels[field])
		fmt.Fprintf(&description, "%s 的%s被 %s 由%s修改为%s。",
			target, name, actor,
			snapshotValueWithLabels(before, targetType, field, labels), snapshotValueWithLabels(after, targetType, field, labels))
	}
	privateFields, _ := after[privateFieldRule.key].([]any)
	for _, value := range privateFields {
		field, _ := value.(string)
		if slices.Contains(privateFieldRule.fields, field) && !slices.Contains(fields, field) {
			fmt.Fprintf(&description, "%s 的%s被 %s 修改了。", target, snapshotFieldName(targetType, field), actor)
			fields = append(fields, field)
		}
	}
	return description.String()
}

// showMemberContactValues 判断会员联系方式是否允许展示快照里的值。
func showMemberContactValues(event Event, field string, before, after any) bool {
	if event.Source != "operator-crm" || event.Target.Type != audit.TargetMember || event.ActionKey != "member.contact.update" {
		return false
	}
	// Legacy contact snapshots contain booleans indicating presence.
	_, beforeIsString := before.(string)
	_, afterIsString := after.(string)
	return beforeIsString && afterIsString && (field == "phone" || field == "email")
}

// isSensitiveSnapshotField 判断指定资源的快照字段是否涉及敏感信息。
func isSensitiveSnapshotField(field string) bool {
	switch strings.ToLower(strings.ReplaceAll(field, "_", "")) {
	case "phone", "phonenumber", "mobile", "email", "realname", "identitynumber":
		return true
	}
	return strings.Contains(strings.ToLower(field), "password")
}

// decodeSnapshot 解码前后快照以便比较值。
func decodeSnapshot(raw json.RawMessage) map[string]any {
	var fields map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		return nil
	}
	return fields
}

// snapshotFieldName 将快照字段名转换为业务显示名称。
func snapshotFieldName(targetType, field string) string {
	if label := lookupDescriptionResource(targetType).fieldLabels[field]; label != "" {
		return label
	}
	return field
}

// enumLabels 将枚举值转为快照中的 JSON 数字键。
func enumLabels[T ~int](labels map[T]string) map[json.Number]string {
	result := make(map[json.Number]string, len(labels))
	for value, label := range labels {
		result[json.Number(strconv.Itoa(int(value)))] = label
	}
	return result
}

// snapshotValue 按资源和字段规则格式化快照值。
func snapshotValue(snapshot map[string]any, targetType, field string) string {
	return snapshotValueWithLabels(snapshot, targetType, field, lookupDescriptionResource(targetType).numberLabels[field])
}

// snapshotValueWithLabels 优先使用上报方提供的显示名，再按来源和资源的枚举翻译。
func snapshotValueWithLabels(snapshot map[string]any, targetType, field string, labels map[json.Number]string) string {
	if display, ok := snapshot["_display"].(map[string]any); ok {
		if label, ok := display[field].(string); ok && label != "" {
			return label
		}
	}
	if number, ok := snapshot[field].(json.Number); ok && labels[number] != "" {
		return labels[number]
	}
	if targetType == audit.TargetActivity && len(labels) > 0 {
		if list, ok := snapshot[field].([]any); ok {
			if len(list) == 0 {
				return "未设置"
			}
			values := make([]string, 0, len(list))
			for _, item := range list {
				number, _ := item.(json.Number)
				if label := labels[number]; label != "" {
					values = append(values, label)
				} else {
					values = append(values, fmt.Sprintf("未知选项（%v）", item))
				}
			}
			return strings.Join(values, "、")
		}
		if snapshot[field] == nil && (field == "allowedClients" || field == "applyLimit" || field == "claimLimit") {
			return "未设置"
		}
	}
	switch value := snapshot[field].(type) {
	case nil:
		return "（空）"
	case string:
		if value == "" {
			return "（空）"
		}
		return value
	case bool:
		if targetType == gameTarget && (field == gameEmbedField || field == gameRedirectField) {
			if value {
				return "支持"
			}
			return "不支持"
		}
		if label := memberSwitchDescriptionLabels[field][value]; label != "" {
			return label
		}
	}
	encoded, _ := json.Marshal(snapshot[field])
	return string(encoded)
}
