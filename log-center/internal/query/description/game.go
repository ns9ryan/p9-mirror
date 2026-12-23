// 本文件负责游戏审计资源、枚举文案和非更新类操作的描述。
package description

import (
	"encoding/json"
	"fmt"
	"strings"

	"oa.98ent.com/p9/log-center/internal/nums"
)

// 上报来源和目标类型与两端游戏 RPC 的审计快照保持一致。
const (
	gameTarget           = "game"
	gameCategoryTarget   = "game-category"
	gameChannelTarget    = "game-channel"
	gameProviderTarget   = "game-provider"
	gameLayoutTarget     = "game-homepage-layout"
	gameTagTarget        = "game-tag"
	gameAllocationTarget = "game-allocation"
	gameSyncTarget       = "game-sync"
	gameDataTarget       = "game-data"

	operatorGameSource = "operator-game-rpc"
	platformGameSource = "platform-game-rpc"

	resourceTypeField = "resource_type"
	objectTypeField   = "object_type"
	gameStatusField   = "status"
	gameSectionsField = "sections"
	gameSettingsField = "settings"
	gameEmbedField    = "supportsEmbed"
	gameRedirectField = "supportsRedirect"
)

// 同一状态码在总站显示为“停用”，在分站显示为“禁用”。
var gameStatusLabels = enumLabels(map[nums.GameStatus]string{
	nums.GameEnabled:  "启用",
	nums.GameDisabled: "停用",
})

var operatorGameStatusLabels = enumLabels(map[nums.OperatorGameStatus]string{
	nums.OperatorGameEnabled:  "启用",
	nums.OperatorGameDisabled: "禁用",
})

var gameLayoutStatusLabels = enumLabels(map[nums.GameLayoutStatus]string{
	nums.GameLayoutEnabled:  "启用",
	nums.GameLayoutDisabled: "禁用",
})

// gameDescriptionResources 限定审计文案可展示的快照字段。
var gameDescriptionResources = map[string]descriptionResource{
	gameTarget: {
		label: "游戏",
		fieldLabels: map[string]string{
			"name":            "游戏名称",
			gameStatusField:   "状态",
			"sortNo":          "排序号",
			"imageUrl":        "游戏图片地址",
			gameEmbedField:    "嵌入支持",
			gameRedirectField: "跳转支持",
		},
		numberLabels: map[string]map[json.Number]string{gameStatusField: gameStatusLabels},
	},
	gameCategoryTarget: {
		label: "游戏分类",
		fieldLabels: map[string]string{
			gameStatusField: "状态",
			"sortNo":        "排序号",
		},
		numberLabels: map[string]map[json.Number]string{gameStatusField: gameStatusLabels},
	},
	gameChannelTarget: {
		label: "游戏渠道",
		fieldLabels: map[string]string{
			gameStatusField: "状态",
			"sortNo":        "排序号",
		},
		numberLabels: map[string]map[json.Number]string{gameStatusField: gameStatusLabels},
	},
	gameProviderTarget: {
		label: "游戏供应商",
		fieldLabels: map[string]string{
			gameStatusField:   "状态",
			"sortNo":          "排序号",
			"logoUrl":         "标志图片地址",
			gameSettingsField: "区域限制",
		},
		numberLabels: map[string]map[json.Number]string{gameStatusField: gameStatusLabels},
	},
	gameLayoutTarget: {
		label: "游戏首页版面",
		fieldLabels: map[string]string{
			gameStatusField:   "状态",
			gameSectionsField: "首页组件配置",
		},
		numberLabels: map[string]map[json.Number]string{gameStatusField: gameLayoutStatusLabels},
	},
	gameTagTarget: {
		label: "游戏标签",
		fieldLabels: map[string]string{
			"name":          "标签名称",
			"nameI18N":      "多语言名称",
			"matchKeywords": "匹配关键字",
			"sortNo":        "排序号",
			gameStatusField: "状态",
		},
		numberLabels: map[string]map[json.Number]string{gameStatusField: enumLabels(map[nums.GameTagStatus]string{
			nums.GameTagNormal: "正常",
			nums.GameTagPaused: "暂停",
		})},
	},
	gameAllocationTarget: {
		label: "分站游戏分配",
		fieldLabels: map[string]string{
			resourceTypeField: "资源类型",
			gameStatusField:   "目标状态",
			"affected":        "影响数量",
			"total":           "总数",
			"created":         "新增数量",
			"deleted":         "删除数量",
			"task_no":         "任务号",
		},
		numberLabels: map[string]map[json.Number]string{gameStatusField: enumLabels(map[nums.GameAllocationStatus]string{
			nums.GameAllocationEnabled:  "启用",
			nums.GameAllocationDisabled: "禁用",
		})},
	},
	gameSyncTarget: {
		label: "游戏同步",
		fieldLabels: map[string]string{
			objectTypeField: "同步对象",
			"checkpoint_id": "检查点编号",
		},
	},
}

// gameResourceLabels 用于分配结果和同步对象的资源类型翻译。
var gameResourceLabels = map[nums.GameResourceType]string{
	nums.GameResourceGame:     "游戏",
	nums.GameResourceCategory: "游戏分类",
	nums.GameResourceChannel:  "游戏渠道",
	nums.GameResourceProvider: "游戏供应商",
	nums.GameResourceTag:      "游戏标签",
	nums.GameResourceLayout:   "游戏首页版面",
	nums.GameResourceCurrency: "币种",
}

// describeOperatorGameDelete 分别展示两种计数。分站删除的前快照是操作前总数，后快照是实际删除条数。
func describeOperatorGameDelete(event Event, actor string) string {
	before, after := decodeSnapshot(event.BeforeSnapshot), decodeSnapshot(event.AfterSnapshot)
	var details []string
	for _, field := range []struct{ key, label string }{
		{"categoryCount", "游戏分类"},
		{"providerCount", "游戏供应商"},
		{"channelCount", "游戏渠道"},
		{"gameCount", "游戏"},
	} {
		total, hasTotal := snapshotNumber(before[field.key])
		deleted, hasDeleted := snapshotNumber(after[field.key])
		var counts []string
		if hasTotal && total >= 0 {
			counts = append(counts, fmt.Sprintf("删除前 %d 条", total))
		}
		if hasDeleted && deleted >= 0 {
			counts = append(counts, fmt.Sprintf("实际删除 %d 条", deleted))
		}
		if len(counts) > 0 {
			details = append(details, field.label+"（"+strings.Join(counts, "，")+"）")
		}
	}
	action := fmt.Sprintf("%s 执行了分站「%s」的游戏数据删除操作", actor, event.Target.ID)
	if len(details) == 0 {
		return action + "。"
	}
	return action + "，" + strings.Join(details, "、") + "。"
}

// 分配类动作仅有结果快照，按动作限定展示字段及顺序。
var gameAllocationActions = map[string]struct {
	format string
	fields []string
}{
	"game.allocation.batch-update": {
		format: "批量修改了分站「%s」的资源分配状态",
		fields: []string{resourceTypeField, gameStatusField, "affected"},
	},
	"game.allocation.delete": {
		format: "删除了分站「%s」的游戏资源分配",
		fields: []string{"affected"},
	},
	"game.allocation.initialize": {
		format: "初始化了分站「%s」的游戏资源分配",
		fields: []string{"total", "created"},
	},
	"game.allocation.publish": {
		format: "发布了分站「%s」的游戏分配",
		fields: []string{"task_no"},
	},
	"game.allocation.save": {
		format: "保存了分站「%s」的资源分配",
		fields: []string{resourceTypeField, "total", "created", "deleted"},
	},
}

// describeGameAction 处理结果快照，普通更新交给通用字段比较逻辑。
func describeGameAction(event Event, actor string) string {
	if event.EventType != "OPERATION" {
		return ""
	}
	if event.Source == operatorGameSource && event.ActionKey == "game.data.delete" && event.Target.Type == gameDataTarget {
		return describeOperatorGameDelete(event, actor)
	}
	if event.Source != platformGameSource {
		return ""
	}
	var snapshot map[string]any
	target := event.Target.Type
	var action string
	var fields []string
	switch target {
	case gameAllocationTarget:
		rule, ok := gameAllocationActions[event.ActionKey]
		if !ok {
			return ""
		}
		action = fmt.Sprintf(rule.format, event.Target.ID)
		fields = rule.fields
	case gameSyncTarget:
		if event.ActionKey != "game.sync.run" {
			return ""
		}
		action = "发起了数据同步"
		fields = []string{objectTypeField, "checkpoint_id"}
	case gameTagTarget:
		switch event.ActionKey {
		case "game.tag.create":
			action = "新增了" + describeTarget(*event.Target)
		case "game.tag.delete":
			action = "删除了" + describeTarget(*event.Target)
			// 删除优先使用原标签，历史记录缺少前快照时回退到结果快照。
			snapshot = decodeSnapshot(event.BeforeSnapshot)
		default:
			return ""
		}
		fields = []string{"name", "nameI18N", "matchKeywords", "sortNo", gameStatusField}
	default:
		return ""
	}
	if len(snapshot) == 0 {
		snapshot = decodeSnapshot(event.AfterSnapshot)
	}
	if target == gameSyncTarget && snapshot[objectTypeField] == nil {
		action += "，同步对象为" + gameResourceName(event.Target.ID)
	}
	var text strings.Builder
	fmt.Fprintf(&text, "%s %s", actor, action)
	for _, field := range fields {
		if snapshot[field] == nil {
			continue
		}
		value := snapshotValue(snapshot, target, field)
		if field == resourceTypeField || field == objectTypeField {
			value = gameResourceName(value)
		}
		fmt.Fprintf(&text, "，%s为%s", snapshotFieldName(target, field), value)
	}
	return text.String() + "。"
}

// gameResourceName 保留未登记的资源编码，便于核对新增类型。
func gameResourceName(code string) string {
	if label := gameResourceLabels[nums.GameResourceType(code)]; label != "" {
		return label
	}
	return code
}

// gameUpdateLabels 只覆盖分站共用的启禁用状态，标签和版面保留各自的枚举。
func gameUpdateLabels(source, targetType, field string, labels map[json.Number]string) map[json.Number]string {
	if source == operatorGameSource && field == gameStatusField {
		switch targetType {
		case gameTarget, gameCategoryTarget, gameChannelTarget, gameProviderTarget:
			return operatorGameStatusLabels
		}
	}
	return labels
}
