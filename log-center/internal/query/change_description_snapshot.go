package query

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

func snapshotInt(raw json.RawMessage, field string) (int64, bool) {
	return snapshotNumber(decodeSnapshot(raw)[field])
}

func snapshotNumber(value any) (int64, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	result, err := number.Int64()
	return result, err == nil
}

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
		if !showMemberContactValues(event, field, before[field], after[field]) &&
			(isSensitiveSnapshotField(field) || (resource.hidePrivateValues && slices.Contains(privateFieldRule.fields, field))) {
			fmt.Fprintf(&description, "%s 的%s被 %s 修改了。", target, name, actor)
			continue
		}
		fmt.Fprintf(&description, "%s 的%s被 %s 由%s修改为%s。",
			target, name, actor,
			snapshotValue(before, event.Target.Type, field), snapshotValue(after, event.Target.Type, field))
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

func showMemberContactValues(event Event, field string, before, after any) bool {
	if event.Source != "operator-crm" || event.Target.Type != "member" || event.ActionKey != "member.contact.update" {
		return false
	}
	// Legacy contact snapshots contain booleans indicating presence.
	_, beforeIsString := before.(string)
	_, afterIsString := after.(string)
	return beforeIsString && afterIsString && (field == "phone" || field == "email")
}

func isSensitiveSnapshotField(field string) bool {
	switch strings.ToLower(strings.ReplaceAll(field, "_", "")) {
	case "phone", "phonenumber", "mobile", "email", "realname", "identitynumber":
		return true
	}
	return strings.Contains(strings.ToLower(field), "password")
}

func decodeSnapshot(raw json.RawMessage) map[string]any {
	var fields map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		return nil
	}
	return fields
}

func snapshotFieldName(targetType, field string) string {
	if label := lookupDescriptionResource(targetType).fieldLabels[field]; label != "" {
		return label
	}
	return field
}

func snapshotValue(snapshot map[string]any, targetType, field string) string {
	// Producers can supply labels for raw values such as domain enums.
	if labels, ok := snapshot["_display"].(map[string]any); ok {
		if label, ok := labels[field].(string); ok && label != "" {
			return label
		}
	}
	labels := lookupDescriptionResource(targetType).numberLabels[field]
	if number, ok := snapshot[field].(json.Number); ok && labels[number] != "" {
		return labels[number]
	}
	if targetType == "activity" && len(labels) > 0 {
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
		if label := memberSwitchDescriptionLabels[field][value]; label != "" {
			return label
		}
	}
	encoded, _ := json.Marshal(snapshot[field])
	return string(encoded)
}
