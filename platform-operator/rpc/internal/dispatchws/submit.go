package dispatchws

import (
	"context"
	"encoding/json"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	"oa.98ent.com/p9/node-dispatch/rpc/pb/nodedispatchrpc/dispatchpb"
)

// taskSubmitted 只表示任务提交结果，Code 沿用 gRPC 状态码；0 为成功，不表示 Agent 已执行。
type taskSubmitted struct {
	RequestID    string          `json:"request_id"`              // 本次 WS 请求编号，重试时可变化。
	Response     json.RawMessage `json:"response,omitempty"`      // 原 SubmitTaskResponse 的 Proto JSON。
	Code         int32           `json:"code"`                    // gRPC 状态码，非 0 时读取错误说明。
	TaskNo       string          `json:"task_no,omitempty"`       // 维护任务的原调度编号。
	Status       int64           `json:"status,omitempty"`        // 维护任务：1待发、2执行中、3成功、4失败。
	SavedAt      int64           `json:"saved_at,omitempty"`      // 分站base首次保存Unix毫秒。
	Stale        bool            `json:"stale,omitempty"`         // 未完成任务超过接管期限。
	ErrorMessage string          `json:"error_message,omitempty"` // 调度端已过滤的错误说明。
}

type submitResult struct {
	data taskSubmitted
	err  error
}

type pendingSubmit struct {
	conn   *coderws.Conn
	result chan submitResult
}

// taskSubmitData 只封装调用编号，业务字段继续由原 Proto 定义。
type taskSubmitData struct {
	RequestID string          `json:"request_id"` // 本次调用编号。
	Request   json.RawMessage `json:"request"`    // 原 SubmitTaskRequest 的 Proto JSON。
}

// SubmitTask 沿用原 RPC 请求和响应；最多等待 10 秒，不自动重发，结果未知时须保留 RequestNo 查询。
func (c *Client) SubmitTask(ctx context.Context, in *dispatchpb.SubmitTaskRequest) (*dispatchpb.SubmitTaskResponse, error) {
	return decodeSubmitted(c.submit(ctx, in)) // 原任务仍按原Proto响应解码。
}

// MaintenanceResult 仅用于维护下发核对，不把调度受理当作分站已经保存。
type MaintenanceResult struct {
	TaskNo  string // 原调度任务编号。
	Code    int32  // 调度受理状态码，保留永久失败与暂时失败的区别。
	Status  int64  // 1待发、2执行中、3成功、4失败。
	SavedAt int64  // 分站base首次保存Unix毫秒。
	Stale   bool   // 任务超时且尚未确认完成，可用原业务编号重新投递。
}

// SubmitMaintenance 复用同一任务连接及请求匹配，di从已有分站节点关系确定目标节点。
func (c *Client) SubmitMaintenance(ctx context.Context, in *dispatchpb.SubmitTaskRequest) (*MaintenanceResult, error) {
	if in == nil || in.Target != "operator-base" || in.TaskType != "APPLY_OPERATOR_MAINTENANCE" {
		return nil, status.Error(codes.InvalidArgument, "维护任务类型无效")
	}
	result := c.submit(ctx, in)
	if result.err != nil {
		return nil, result.err
	}
	if result.data.Code == 0 && (result.data.TaskNo == "" || result.data.Status < 1 || result.data.Status > 4 ||
		result.data.Status == 3 && result.data.SavedAt <= 0) {
		return nil, status.Error(codes.Internal, "维护调度回复缺少有效执行状态")
	}
	return &MaintenanceResult{
		TaskNo:  result.data.TaskNo,  // 同一请求的调度编号。
		Code:    result.data.Code,    // 后台区分永久拒绝和可重试故障。
		Status:  result.data.Status,  // 尚未完成不能标记为已保存。
		SavedAt: result.data.SavedAt, // 仅分站成功回执提供。
		Stale:   result.data.Stale,   // 超时任务保持业务去重编号。
	}, nil
}

// submit 在已有WS上发送一条任务，统一限制编码大小、匹配应答和释放等待者。
func (c *Client) submit(ctx context.Context, in *dispatchpb.SubmitTaskRequest) submitResult {
	if err := ctx.Err(); err != nil {
		return submitResult{err: status.FromContextError(err).Err()}
	}
	if in == nil {
		return submitResult{err: status.Error(codes.InvalidArgument, "调度任务不能为空")}
	}
	// Proto JSON 保留原字段类型，Params 仍是原 RPC 定义的 JSON 字符串。
	request, err := protojson.Marshal(in)
	if err != nil {
		return submitResult{err: status.Error(codes.InvalidArgument, "调度任务编码失败")}
	}
	requestID := uuid.NewString() // 只匹配当前WS调用，业务去重仍使用Proto内原RequestNo。
	data, err := json.Marshal(struct {
		Type string         `json:"type"` // 仅提交任务，不是 Agent 执行结果。
		Data taskSubmitData `json:"data"` // 调用编号和原 Proto 请求。
	}{
		Type: "task_submit", // operator 提交调度任务。
		Data: taskSubmitData{
			RequestID: requestID, // 每次调用独立匹配，幂等仍使用 RequestNo。
			Request:   request,   // 原 Proto 请求，不重复定义业务字段。
		},
	})
	if err != nil || len(data) > 4<<20 {
		return submitResult{err: status.Error(codes.InvalidArgument, "调度任务编码失败或超过 4 MiB")}
	}
	waiter, err := c.register(requestID) // 固定当前认证连接并登记等待者，先登记再发送以接收快速回复。
	if err != nil {
		return submitResult{err: err}
	}
	defer c.unregister(requestID) // 结束时释放本次等待者，不改变调度已保存的任务。
	sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err = waiter.conn.Write(sendCtx, coderws.MessageText, data); err != nil {
		return submitResult{err: status.Error(codes.Unavailable, "调度 WS 写入失败，结果未知，请保留请求编号查询")}
	}
	select {
	case <-sendCtx.Done():
		return submitResult{err: status.Error(status.FromContextError(sendCtx.Err()).Code(), "等待调度回复已超时或取消，结果未知")}
	case result := <-waiter.result:
		return result // 恢复原RPC响应或错误，仅代表提交结果，不代表agent执行完成。
	}
}

// register 只登记已完成认证的连接；离线或在途请求已达 128 条时直接返回，不在内存排队。
func (c *Client) register(requestID string) (*pendingSubmit, error) {
	if c == nil {
		return nil, status.Error(codes.Unavailable, "调度 WS 未启用")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil, status.Error(codes.Unavailable, "调度 WS 未连接")
	}
	if len(c.pending) >= 128 {
		return nil, status.Error(codes.ResourceExhausted, "调度 WS 在途请求过多")
	}
	if c.pending[requestID] != nil {
		return nil, status.Error(codes.AlreadyExists, "调度 WS 请求正在等待回复")
	}
	waiter := &pendingSubmit{
		conn:   c.conn,                     // 固定本次调用使用的连接。
		result: make(chan submitResult, 1), // 只接收一次提交结果。
	}
	c.pending[requestID] = waiter
	return waiter, nil
}

// unregister 释放当前等待者，超时后的迟到回复直接丢弃。
func (c *Client) unregister(requestID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, requestID)
}

// handleSubmitted 只接受提交回复，不能把 Agent 的 task_result 当成提交结果。
func (c *Client) handleSubmitted(data []byte) error {
	var message struct {
		Type string        `json:"type"` // 必须为 task_submitted。
		Data taskSubmitted `json:"data"` // 按 request_id 分发。
	}
	if json.Unmarshal(data, &message) != nil || message.Type != "task_submitted" {
		return status.Error(codes.Internal, "调度 WS 回复格式或类型无效")
	}
	if uuid.Validate(message.Data.RequestID) != nil || message.Data.Code < 0 || message.Data.Code > 16 {
		return status.Error(codes.Internal, "调度 WS 回复编号或状态码无效")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if waiter := c.pending[message.Data.RequestID]; waiter != nil {
		select {
		case waiter.result <- submitResult{data: message.Data}: // 唤醒对应调用。
		default:
		}
	}
	return nil
}

// decodeSubmitted 恢复原 RPC 响应和错误码；成功回复必须包含任务编号。
func decodeSubmitted(result submitResult) (*dispatchpb.SubmitTaskResponse, error) {
	if result.err != nil {
		return nil, result.err
	}
	if result.data.Code != int32(codes.OK) {
		return nil, status.Error(codes.Code(result.data.Code), result.data.ErrorMessage)
	}
	var response dispatchpb.SubmitTaskResponse
	if protojson.Unmarshal(result.data.Response, &response) != nil || response.TaskNo == "" {
		return nil, status.Error(codes.Internal, "调度 WS 提交回复缺少有效任务编号")
	}
	return &response, nil
}

// disconnect 断线时唤醒该连接的等待者，不自动重发；实际任务结果须按原 RequestNo 查询。
func (c *Client) disconnect(conn *coderws.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == conn {
		c.conn = nil
	}
	for _, waiter := range c.pending {
		if waiter.conn != conn {
			continue
		}
		select {
		case waiter.result <- submitResult{
			err: status.Error(codes.Unavailable, "调度 WS 已断开，任务结果未知，请保留请求编号查询"), // 不认定失败。
		}:
		default:
		}
	}
}
