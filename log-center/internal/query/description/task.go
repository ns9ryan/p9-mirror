// 本文件负责任务配置和奖励订单的审计描述。
package description

import (
	"encoding/json"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/log-center/internal/nums"
)

var taskDescriptionResources = map[string]descriptionResource{
	audit.TargetTaskConfig: {
		label: "任务配置",
		fieldLabels: map[string]string{
			"status":           "状态",
			"completionAmount": "完成条件金额",
			"rewardAmount":     "奖励金额",
			"payoutMode":       "派发方式",
			"sort":             "排序",
		},
		numberLabels: map[string]map[json.Number]string{
			"status": enumLabels(map[nums.TaskConfigStatus]string{
				nums.TaskConfigStatusEnabled:  "启用",
				nums.TaskConfigStatusDisabled: "禁用",
			}),
		},
	},
	audit.TargetTaskReward: {
		label: "任务奖励订单",
		fieldLabels: map[string]string{
			"status": "状态",
		},
		numberLabels: map[string]map[json.Number]string{
			"status": enumLabels(map[nums.TaskRewardStatus]string{
				nums.TaskStatusPendingClaim:    "待领取",
				nums.TaskStatusPendingDispatch: "待派发",
			}),
		},
	},
	audit.TargetTaskGlobalConfig: {
		label: "任务全局配置",
		fieldLabels: map[string]string{
			"autoLevelIds":     "自动层级",
			"fixedLevelIds":    "固定层级",
			"turnoverMultiple": "洗码倍数",
			"clientTypes":      "客户端类型",
			"limitDevice":      "同设备领取限制",
			"effectTime":       "生效时间",
			"status":           "开关",
		},
	},
}

// describeTaskOperation 根据任务动作和快照生成变更描述。
func describeTaskOperation(event Event, actor string) string {
	switch event.ActionKey {
	case "task.reward.status.update":
		target := describeTarget(*event.Target)
		after := decodeSnapshot(event.AfterSnapshot)
		if orderNo, _ := after["orderNo"].(string); orderNo != "" {
			target = resourceLabel(audit.TargetTaskReward) + "-" + orderNo
		}
		return describeUpdatedFields(event, actor, target, true)
	case "task.global-config.update":
		target := "站点-" + event.Target.ID + " 的任务全局配置"
		return describeUpdatedFields(event, actor, target, true) + describeSettingsChanges(event, actor, target)
	case "task.config.update":
		target := describeTarget(*event.Target)
		return describeUpdatedFields(event, actor, target, true) + describeSettingsChanges(event, actor, target)
	}
	return ""
}
