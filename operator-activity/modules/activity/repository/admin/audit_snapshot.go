package admin

import (
	"encoding/json"
	"strings"

	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

// AuditActivityName uses the Chinese name when available, otherwise the first
// nonempty name in language-code order.
func AuditActivityName(items []ActivityI18nInput) string {
	var name, lang string
	for _, item := range items {
		if strings.TrimSpace(item.Name) == "" {
			continue
		}
		if strings.EqualFold(item.Lang, "zh-CN") {
			return item.Name
		}
		if name == "" || item.Lang < lang {
			name, lang = item.Name, item.Lang
		}
	}
	return name
}

func activitySnapshot(row *ent.Activity) map[string]any {
	snapshot := map[string]any{
		"type": row.Type, "status": row.Status, "applyMode": row.ApplyMode,
		"cycleMode": row.CycleMode, "section": row.Section, "isPermanent": row.IsPermanent,
		"openAt": row.OpenAt, "closeAt": row.CloseAt, "releaseAt": row.ReleaseAt,
		"autoAudit": row.AutoAudit, "autoAuditMaxAmt": row.AutoAuditMaxAmt,
		"wageringMultiplier": row.WageringMultiplier, "wageringBase": row.WageringBase,
		"payoutMode": row.PayoutMode, "payoutTiming": row.PayoutTiming,
		"claimExpireSec": row.ClaimExpireSec, "allowedClients": row.AllowedClients,
		"allowedFixedLevel": row.AllowedFixedLevel, "allowedAutoLevel": row.AllowedAutoLevel,
		"allowedGameIds": row.AllowedGameIds, "allowedAgentIds": row.AllowedAgentIds,
		"applyLimit": row.ApplyLimit, "claimLimit": row.ClaimLimit,
		"showInList": row.ShowInList, "showInSidebar": row.ShowInSidebar, "sortWeight": row.SortWeight,
		"_display": autoAuditDisplay(row.AutoAudit),
	}
	var settings types.ActivitySettings
	if err := json.Unmarshal([]byte(row.Settings), &settings); err == nil {
		snapshot["settings"] = settings
	}
	return snapshot
}

func autoAuditDisplay(enabled bool) map[string]string {
	if enabled {
		return map[string]string{"autoAudit": "开启"}
	}
	return map[string]string{"autoAudit": "关闭"}
}
