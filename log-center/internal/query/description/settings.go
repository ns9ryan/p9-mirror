// 本文件负责配置快照的比较与展示。
package description

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"oa.98ent.com/p9/common/audit"
)

type settingsField struct {
	label    string
	children map[string]settingsField
}

var rewardSettingsFields = map[string]settingsField{
	"id": {label: "规则 ID"}, "threshold": {label: "达标门槛"}, "amount": {label: "金额或次数"},
	"rate": {label: "比例或权重"}, "max_bonus": {label: "最大奖金"},
	"min_bonus": {label: "最小奖金"}, "count": {label: "次数"},
}

var checkInDaySettingsFields = map[string]settingsField{
	"day": {label: "周期天数序号"}, "amount": {label: "基础奖励"}, "extra_amount": {label: "额外奖励"},
	"min_deposit": {label: "最低当日充值"}, "min_wagering": {label: "最低当日有效投注"},
	"reward_type": {label: "奖励类型"}, "min_amount": {label: "随机奖励最小金额"},
	"max_amount": {label: "随机奖励最大金额"},
}

var activitySettingsFields = map[string]settingsField{
	"deposit_reward_type": {label: "充值奖励类型"}, "bet_claim_mode": {label: "投注奖励领取模式"},
	"bonus_mode": {label: "奖励模式"}, "reward_schemas": {label: "奖励阶梯", children: rewardSettingsFields},
	"refer_config": {label: "推荐配置", children: map[string]settingsField{
		"min_deposit_amount": {label: "最低充值金额"}, "min_bet_amount": {label: "最低投注金额"},
		"ip_limit": {label: "同 IP 限制"}, "device_limit": {label: "同设备限制"},
	}},
	"luck_wheel": {label: "幸运转盘配置", children: map[string]settingsField{
		"wheel_trigger_mode": {label: "触发方式"},
		"bet_schemas":        {label: "投注阶梯", children: rewardSettingsFields},
		"deposit_schemas":    {label: "充值阶梯", children: rewardSettingsFields},
	}},
	"check_in": {label: "签到配置", children: map[string]settingsField{
		"mode": {label: "签到模式"}, "member_scope": {label: "参与条件"},
		"cycle_days": {label: "周期天数"}, "force_reset_day": {label: "强制重置日"},
		"reward_mode": {label: "奖励模式"}, "day_schemas": {label: "单天奖励", children: checkInDaySettingsFields},
		"vip_groups": {label: "VIP 奖励分组", children: map[string]settingsField{
			"vip_levels": {label: "VIP 等级"}, "day_schemas": {label: "单天奖励", children: checkInDaySettingsFields},
		}},
	}},
}

type settingsValue struct {
	label   string
	value   any
	display string
}

// describeSettingsChanges 比较配置快照并生成逐项变更说明。
func describeSettingsChanges(event Event, actor, target string) string {
	oldSettings, oldOK := decodeSnapshot(event.BeforeSnapshot)["settings"].(map[string]any)
	newSettings, newOK := decodeSnapshot(event.AfterSnapshot)["settings"].(map[string]any)
	if !oldOK || !newOK {
		return ""
	}
	targetType := event.Target.Type
	schema := activitySettingsFields
	if targetType != audit.TargetActivity {
		schema = make(map[string]settingsField)
		for field, label := range lookupDescriptionResource(targetType).fieldLabels {
			schema[field] = settingsField{label: label}
		}
	}
	before, after := make(map[string]settingsValue), make(map[string]settingsValue)
	collectSettingsValues(before, oldSettings, schema, "", "", targetType)
	collectSettingsValues(after, newSettings, schema, "", "", targetType)

	var changed []string
	for path, old := range before {
		if new, exists := after[path]; !exists || !reflect.DeepEqual(old.value, new.value) {
			changed = append(changed, path)
		}
	}
	for path := range after {
		if _, exists := before[path]; !exists {
			changed = append(changed, path)
		}
	}
	slices.Sort(changed)
	var description strings.Builder
	for _, path := range changed {
		old, new := before[path], after[path]
		label := old.label
		if label == "" {
			label = new.label
		}
		fmt.Fprintf(&description, "%s 的%s被 %s 由%s修改为%s。", target, label, actor, old.text(), new.text())
	}
	return description.String()
}

// text 将配置字段的值格式化为可展示文本。
func (v settingsValue) text() string {
	if v.label == "" {
		return "（空）"
	}
	return v.display
}

// collectSettingsValues 从配置快照提取参与比较的字段和值。
func collectSettingsValues(dest map[string]settingsValue, values map[string]any, schema map[string]settingsField, prefix, labelPrefix, targetType string) {
	for key, field := range schema {
		value, present := values[key]
		if !present || value == nil {
			continue
		}
		path, label := prefix+key, labelPrefix+field.label
		if field.children == nil {
			dest[path] = settingsValue{label: label, value: value, display: snapshotValue(values, targetType, key)}
			continue
		}
		switch nested := value.(type) {
		case map[string]any:
			collectSettingsValues(dest, nested, field.children, path+".", label+"的", targetType)
		case []any:
			for i, item := range nested {
				if obj, ok := item.(map[string]any); ok {
					collectSettingsValues(dest, obj, field.children, fmt.Sprintf("%s.%09d.", path, i),
						fmt.Sprintf("%s第%d项的", label, i+1), targetType)
				}
			}
		}
	}
}
