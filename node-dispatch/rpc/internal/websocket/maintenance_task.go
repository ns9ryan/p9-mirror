package websocket

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	"oa.98ent.com/p9/node-dispatch/rpc/ent/operatornode"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/protocol"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/task"
	"oa.98ent.com/p9/node-dispatch/rpc/pb/nodedispatchrpc/dispatchpb"
)

// submitMaintenanceTask 供platform-operator下发指定维护任务，其他服务的原任务流程不变。
func (s *Server) submitMaintenanceTask(ctx context.Context, conn *coderws.Conn, data json.RawMessage) error {
	in, err := decodeMaintenanceTask(data)
	ack := map[string]any{
		"request_id": in.RequestID,                 // 有效调用编号用于匹配回复，格式错误时为空。
		"code":       int32(codes.InvalidArgument), // 只有通过解析和原任务提交才改为成功。
	}
	if err != nil {
		return sendMaintenanceTaskReply(ctx, conn, ack)
	}
	req := in.Request
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second) // 不让同连接提交长时间占用读取循环。
	defer cancel()
	link, err := s.svcCtx.DB.OperatorNode.Query().
		Where(operatornode.OperatorCodeEQ(in.OperatorCode)).
		WithNode().
		Only(callCtx)
	if err != nil {
		ack["code"] = int32(codes.Unavailable)
		return sendMaintenanceTaskReply(ctx, conn, ack)
	}
	owner, err := link.Edges.NodeOrErr()
	if err != nil {
		return err
	}
	submission := task.SubmitRequest{
		RequestNo: req.RequestNo,               // 重复提交返回同一调度任务。
		Target:    req.Target,                  // 固定为分站base。
		TaskType:  req.TaskType,                // 固定维护任务类型。
		NodeCode:  owner.Code,                  // 忽略调用方node_code，使用已有分站节点关系。
		Params:    json.RawMessage(req.Params), // 保留原指令，agent与base继续业务校验。
	}
	result, submitErr := s.svcCtx.Task.Submit(callCtx, submission)
	// 提交结果未知也查询原编号；下发后断线不等于没有入库。
	row, err := s.svcCtx.Task.MaintenanceTaskStatus(callCtx, submission) // 复用原幂等校验，兼容JSONB排版。
	if err != nil {
		ack["code"] = int32(codes.Unavailable)
		if status.Code(err) == codes.AlreadyExists {
			ack["code"] = int32(codes.AlreadyExists)
		}
		if submitErr == nil && result != nil {
			ack["task_no"] = result.TaskNo
		}
		return sendMaintenanceTaskReply(ctx, conn, ack)
	}
	ack["code"] = int32(0)      // 原调度任务已保存。
	ack["task_no"] = row.TaskNo // 原任务编号，后续继续核对。
	ack["status"] = row.Status  // 待发、执行中、成功或失败。
	ack["stale"] = row.Status < 3 && time.Since(row.CreatedAt) > 30*time.Second
	if row.Status == 3 {
		ack["saved_at"] = maintenanceSavedAt(row.Result)
	}
	return sendMaintenanceTaskReply(ctx, conn, ack)
}

// sendMaintenanceTaskReply 回复提交及持久化执行状态，不把其他服务任务暴露给base。
func sendMaintenanceTaskReply(ctx context.Context, conn *coderws.Conn, ack map[string]any) error {
	data, err := json.Marshal(ack)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(protocol.Message{
		Type: protocol.MessageTypeTaskSubmitted, // 仍是原任务提交回复。
		Data: data,                              // 补充该维护任务的执行进度。
	})
	if err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(writeCtx, coderws.MessageText, payload)
}

// maintenanceSavedAt 接受原Proto JSON的savedAt及兼容snake_case，int64字符串不丢精度。
func maintenanceSavedAt(data json.RawMessage) int64 {
	var result map[string]json.RawMessage
	if json.Unmarshal(data, &result) != nil {
		return 0
	}
	raw := result["savedAt"]
	if len(raw) == 0 {
		raw = result["saved_at"]
	}
	var number json.Number
	if json.Unmarshal(raw, &number) != nil {
		return 0
	}
	value, _ := number.Int64()
	return value
}

// maintenanceTaskRequest 只保存已核对的调用编号、请求和目标站点，不信任外部node_code。
type maintenanceTaskRequest struct {
	RequestID    string                        // 当前WS调用编号。
	Request      *dispatchpb.SubmitTaskRequest // 原调度契约。
	OperatorCode string                        // di根据此编码查已有节点关系。
}

// decodeMaintenanceTask 只解析本业务任务；调用编号有效时，参数错误也能回到对应等待者。
func decodeMaintenanceTask(data json.RawMessage) (maintenanceTaskRequest, error) {
	var input protocol.TaskSubmitData
	result := maintenanceTaskRequest{}
	if json.Unmarshal(data, &input) != nil || uuid.Validate(input.RequestID) != nil {
		return result, status.Error(codes.InvalidArgument, "维护调用编号无效")
	}
	result.RequestID = input.RequestID
	result.Request = &dispatchpb.SubmitTaskRequest{}
	var params struct {
		DeliveryNo   string `json:"delivery_no"`   // 同一业务投递编号。
		OperatorCode string `json:"operator_code"` // 分站真实编码。
	}
	req := result.Request
	if protojson.Unmarshal(input.Request, req) != nil || req.Target != "operator-base" ||
		req.TaskType != "APPLY_OPERATOR_MAINTENANCE" || json.Unmarshal([]byte(req.Params), &params) != nil ||
		params.DeliveryNo == "" || params.OperatorCode == "" || len(req.RequestNo) > 128 ||
		!strings.HasPrefix(req.RequestNo, "maintenance-"+params.DeliveryNo+"-") {
		return result, status.Error(codes.InvalidArgument, "维护任务内容无效")
	}
	result.OperatorCode = params.OperatorCode
	return result, nil
}
