package maintenance

import (
	"regexp"
)

// Text 保存一种语言的维护通知，与传输Proto的字段对应。
type Text struct {
	LanguageCode string `json:"language_code"` // 语言编码。
	Text         string `json:"text"`          // 管理员填写的纯文本。
}

// OperatorMaintenanceCommand 是后台维护专用指令；会员和H5不在本期执行范围。
type OperatorMaintenanceCommand struct {
	SyncOpen     bool   `json:"sync_open,omitempty"` // 无计划踢线同步开放，旧快照缺省不解除维护。
	Revision     int64  `json:"revision"`            // 每个分站递增，旧版本不可覆盖当前计划。
	Action       string `json:"action"`              // apply、open、kick。
	StartsAt     int64  `json:"starts_at"`           // apply开始Unix毫秒；kick可携带当前计划，open为0。
	EndsAt       int64  `json:"ends_at"`             // apply结束Unix毫秒；kick可携带当前计划，open为0。
	NotifyBefore bool   `json:"notify_before"`       // 提前120秒提醒管理员，维护到点默认踢线。
	AutoOpen     bool   `json:"auto_open,omitempty"` // 自动到期开放；历史快照省略时为手动。
	Messages     []Text `json:"messages,omitempty"`  // 当前计划文案；省略空数组兼容旧指令。
	CreatedAt    int64  `json:"created_at"`          // 指令首次保存Unix毫秒，单独踢线超过5分钟不再执行。
}

var MaintenanceRequestPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
