package protocol

import "encoding/json"

const (
	MessageTypeNoticeSubmit      = "notice_submit"       // 总站提交一条分站通知。
	MessageTypeNoticeAccepted    = "notice_accepted"     // 调度保存结果，不是分站保存回执。
	MessageTypeNoticeStatusQuery = "notice_status_query" // 总站查询持久化分站保存结果。
	MessageTypeNoticeStatus      = "notice_status"       // 调度返回当前持久化进度。
)

// NoticeText 一种语言的通知标题或正文。
type NoticeText struct {
	LanguageCode string `json:"language_code"` // 语言编码，与标题、正文一一对应。
	Text         string `json:"text"`          // 非空文字。
}

// NoticeSubmitData 独立的通知协议，不包含可任意执行的节点任务参数。
type NoticeSubmitData struct {
	MessageID           int64            `json:"message_id"`                     // 总站通知 ID。
	DeliveryNo          string           `json:"delivery_no"`                    // 单分站投递编号，重试不变。
	OperatorID          int64            `json:"operator_id"`                    // 总站分站 ID，不作为调度本地主键。
	OperatorCode        string           `json:"operator_code"`                  // 按此编码定位分站通知连接，不查询 Agent 节点。
	Type                string           `json:"type"`                           // 本阶段只接收 official 手动通知。
	Titles              []NoticeText     `json:"titles"`                         // 多语言标题。
	Contents            []NoticeText     `json:"contents"`                       // 多语言正文。
	ExpiresAt           int64            `json:"expires_at"`                     // Unix 毫秒，0 永久有效。
	Maintenance         json.RawMessage  `json:"maintenance,omitempty"`          // 预留维护数据，本阶段不支持。
	OperatorMaintenance *json.RawMessage `json:"operator_maintenance,omitempty"` // 旧指令字段，仅识别并拒绝，不传输维护任务。
	SenderID            int64            `json:"sender_id"`                      // 总站创建管理员 ID。
	SentAt              int64            `json:"sent_at"`                        // 本次提交时间，不参与重复请求内容比较。
}

// NoticeAcceptedData 只有任务持久化成功后才返回 accepted=true。
type NoticeAcceptedData struct {
	DeliveryNo   string `json:"delivery_no"`             // 原投递编号。
	MessageID    int64  `json:"message_id"`              // 原通知 ID。
	OperatorCode string `json:"operator_code"`           // 原分站编码。
	TaskNo       string `json:"task_no"`                 // 已保存的调度任务编号。
	Accepted     bool   `json:"accepted"`                // 仅表示调度已保存，不表示分站收到。
	Retryable    bool   `json:"retryable"`               // 参数、权限和内容冲突错误为 false。
	ErrorMessage string `json:"error_message,omitempty"` // 通用错误，不包含数据库或密钥信息。
	Status       int64  `json:"status"`                  // 0待发、1待回执、2重试、3已保存、4失败、5过期。
	ReceivedAt   int64  `json:"received_at"`             // 状态3的分站首次保存时间，其他状态为0。
}

// NoticeStatusQuery 使用原通知和分站身份，查询不重新创建任务。
type NoticeStatusQuery struct {
	DeliveryNo   string `json:"delivery_no"`   // 原投递编号。
	MessageID    int64  `json:"message_id"`    // 原通知ID。
	OperatorCode string `json:"operator_code"` // 原接收分站。
}

const (
	MessageTypeNoticeReady   = "notice_ready"   // 通知客户端认证通过，不代表通知已保存。
	MessageTypeNoticeDeliver = "notice_deliver" // 调度向分站下发通知正文，不是保存回执。
	MessageTypeNoticeReceipt = "notice_receipt" // 分站保存结果，须匹配连接身份和下发编号。
)

// NoticeReadyData 确认节点通知客户端身份和协议版本。
type NoticeReadyData struct {
	NodeCode        string `json:"node_code"`        // 原节点认证核实的节点编码。
	ProtocolVersion int    `json:"protocol_version"` // 当前为3，节点连接接收其所属分站通知并返回回执。
}

// NoticeReceiptData 仅接收认证节点所属分站及最近下发编号的结果。
type NoticeReceiptData struct {
	AttemptID    string `json:"attempt_id"`              // 调度本次下发编号，重试会变化。
	DeliveryNo   string `json:"delivery_no"`             // 原投递编号，重试不变。
	MessageID    int64  `json:"message_id"`              // 原通知ID。
	OperatorCode string `json:"operator_code"`           // 须属于当前认证节点。
	Success      bool   `json:"success"`                 // true仅表示分站RPC确认已保存。
	Retryable    bool   `json:"retryable"`               // 临时故障为true，内容冲突等为false。
	ReceivedAt   int64  `json:"received_at"`             // 分站首次保存时间，Unix毫秒，失败为0。
	ErrorMessage string `json:"error_message,omitempty"` // 通用原因，调度不直接保存此不可信文字。
}
