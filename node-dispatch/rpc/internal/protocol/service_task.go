package protocol

import "encoding/json"

const (
	MessageTypeTaskSubmit    = "task_submit"    // operator 提交任务。
	MessageTypeTaskSubmitted = "task_submitted" // 任务提交回复，与 Agent 的 task_result 区分。
)

// TaskSubmitData 沿用原 SubmitTaskRequest 的 Proto JSON，外层编号用于匹配本次 WS 请求。
type TaskSubmitData struct {
	RequestID string          `json:"request_id"` // 本次调用 UUID；重试时可变化。
	Request   json.RawMessage `json:"request"`    // 原 Proto 请求，request_no 幂等编号在此保留。
}

// TaskSubmittedData 沿用原 SubmitTaskResponse；提交成功不表示 Agent 已执行成功。
type TaskSubmittedData struct {
	RequestID    string          `json:"request_id"`              // 对应本次 WS 请求。
	Response     json.RawMessage `json:"response,omitempty"`      // 原响应的 Proto JSON，包含 task_no。
	Code         int32           `json:"code"`                    // gRPC 状态码；0 成功，其他值为失败。
	ErrorMessage string          `json:"error_message,omitempty"` // 已过滤的错误，不含 SQL 和连接信息。
}
