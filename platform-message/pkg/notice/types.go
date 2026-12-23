// Package notice 定义总站到分站的通知正文和保存回执。
package notice

import "encoding/json"

// Type 通知类型。
type Type string

const (
	TypeOfficial    Type = "official"    // 管理员主动创建的官方通知。
	TypeMaintenance Type = "maintenance" // 旧维护类型标记，当前通知通道拒绝该类型。
)

// LocalizedText 单种语言的标题或正文；同一组中的语言不能重复。
type LocalizedText struct {
	LanguageCode string `json:"language_code"` // 必填，使用系统配置的语言编码，如 en、zh-CN。
	Text         string `json:"text"`          // 必填，该语言的标题或正文。
}

// ReceiverScope 接收分站范围，只能包含当前管理员有权操作的分站。
// 选择全部时，创建任务需保存当时的分站列表，重试仍使用这份列表。
type ReceiverScope struct {
	IsAll       bool    `json:"is_all"`       // true 全部分站，此时 operator_ids 留空；false 指定分站。
	OperatorIDs []int64 `json:"operator_ids"` // 指定分站时必填；ID 为正整数，不能重复，服务端需校验操作权限。
}

// CreateRequest 总站创建官方通知的请求，创建人取自登录身份。
// 标题和正文均必填，支持多语言，语言需一一对应。时间统一使用 Unix 毫秒时间戳。
type CreateRequest struct {
	RequestNo   string          `json:"request_no"`   // 必填，请求编号；重试使用原编号，防止重复创建通知。
	Type        Type            `json:"type"`         // 必填，手动创建时为 official。
	Receivers   ReceiverScope   `json:"receivers"`    // 接收通知的全部或指定分站。
	Titles      []LocalizedText `json:"titles"`       // 多语言标题，每个语言一条，不重复。
	Contents    []LocalizedText `json:"contents"`     // 多语言正文，语言须与标题对应。
	ScheduledAt int64           `json:"scheduled_at"` // 0 立即发送，正数为计划发送时间。
	ExpiresAt   int64           `json:"expires_at"`   // 0 永久有效，正数为有效期截止时间，须晚于实际或计划发送时间。
}

// DispatchData 总站发给单个分站的通知，保留全部语言的标题和正文。
// 每个分站使用独立投递编号，重试沿用原编号，分站按编号避免重复保存。
type DispatchData struct {
	MessageID           int64            `json:"message_id"`                     // 总站生成的通知 ID，同一通知的各分站共用。
	DeliveryNo          string           `json:"delivery_no"`                    // 总站生成的单分站投递编号，重试时不变。
	OperatorID          int64            `json:"operator_id"`                    // 接收分站在总站的 ID。
	OperatorCode        string           `json:"operator_code"`                  // 接收分站编码，调度按现有分站节点关系路由，须与投递记录一致。
	Type                Type             `json:"type"`                           // official 官方通知，maintenance 维护通知。
	Titles              []LocalizedText  `json:"titles"`                         // 总站已保存的多语言标题。
	Contents            []LocalizedText  `json:"contents"`                       // 总站已保存的多语言正文。
	ExpiresAt           int64            `json:"expires_at"`                     // Unix毫秒；0永久，过期不展示，已发出的未知结果仍按原编号核对。
	Maintenance         *json.RawMessage `json:"maintenance,omitempty"`          // 旧维护字段，仅识别并拒绝，普通通知留空。
	OperatorMaintenance *json.RawMessage `json:"operator_maintenance,omitempty"` // 旧指令字段，仅用于拒绝错误入口，不执行维护。
	SenderID            int64            `json:"sender_id"`                      // 创建通知的总站管理员 ID，取自已认证身份。
	SentAt              int64            `json:"sent_at"`                        // 本次实际发送时间，Unix 毫秒。
}

// ReceiptData 分站返回的通知保存结果，成功不代表管理员已读。
// 通知已存在时也返回成功；调度核对回执分站属于认证节点，总站核对原投递记录。
type ReceiptData struct {
	MessageID    int64  `json:"message_id"`              // 收到的通知 ID。
	DeliveryNo   string `json:"delivery_no"`             // 原投递编号，用于定位单分站发送记录。
	OperatorCode string `json:"operator_code"`           // 返回结果的分站编码，须属于认证节点且与原投递记录一致。
	Success      bool   `json:"success"`                 // true 已保存或确认已存在，false 处理失败。
	ErrorMessage string `json:"error_message,omitempty"` // 失败原因，成功时留空；禁止包含密码、密钥等敏感信息。
	ReceivedAt   int64  `json:"received_at"`             // 首次保存成功的 Unix 毫秒时间戳，失败时为 0。
	Retryable    bool   `json:"retryable"`               // 失败时true允许按原投递编号重试；成功时false。
}
