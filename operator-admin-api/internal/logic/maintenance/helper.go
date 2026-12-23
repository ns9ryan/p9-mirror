package maintenance

import (
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	maintenance "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

// maintenanceMessages 状态和历史详情共用纯文案转换，避免泄露内部会话进度。
func maintenanceMessages(messages []*maintenance.MaintenanceText) []types.MaintenanceText {
	result := make([]types.MaintenanceText, 0, len(messages))
	for _, item := range messages {
		result = append(result, types.MaintenanceText{
			LanguageCode: item.GetLanguageCode(), // 原语言编码。
			Text:         item.GetText(),         // 原维护纯文本，前端按文本展示。
		})
	}
	return result
}
