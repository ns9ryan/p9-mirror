package taskservicelogic

import (
	"time"

	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/task/constants"
)

func taskConfigSnapshot(row *ent.TaskConfig) map[string]any {
	payoutLabel := map[string]string{constants.PayoutModeManual: "手动", constants.PayoutModeAuto: "自动"}[row.PayoutMode]
	return map[string]any{"settings": map[string]any{
		"status": row.Status, "completionAmount": row.CompletionAmount,
		"rewardAmount": row.RewardAmount, "payoutMode": row.PayoutMode, "sort": row.Sort,
		"_display": map[string]string{"payoutMode": payoutLabel},
	}}
}

func taskGlobalConfigSnapshot(row *ent.TaskGlobalConfig) map[string]any {
	var effectTime int64
	effectLabel := "未设置"
	if row.EffectTime != nil {
		effectTime = row.EffectTime.UnixMilli()
		effectLabel = row.EffectTime.In(time.FixedZone("UTC+8", 8*60*60)).Format("2006-01-02 15:04:05.000") + "（北京时间）"
	}
	return map[string]any{"settings": map[string]any{
		"autoLevelIds": row.AutoLevelIds, "fixedLevelIds": row.FixedLevelIds,
		"turnoverMultiple": row.TurnoverMultiple, "clientTypes": row.ClientTypes,
		"limitDevice": row.LimitDevice, "status": row.Status, "effectTime": effectTime,
		"_display": map[string]string{"effectTime": effectLabel},
	}}
}
