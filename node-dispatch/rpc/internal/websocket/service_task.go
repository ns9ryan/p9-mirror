package websocket

import (
	"context"
	"encoding/json"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	dispatchservicelogic "oa.98ent.com/p9/node-dispatch/rpc/internal/logic/dispatchservice"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/protocol"
	"oa.98ent.com/p9/node-dispatch/rpc/pb/nodedispatchrpc/dispatchpb"
)

// submitServiceTask 恢复原 Proto 请求，复用 RPC Logic 的校验、幂等、保存和 Agent 下发；不再调用一次 gRPC。
func (s *Server) submitServiceTask(ctx context.Context, conn *coderws.Conn, data json.RawMessage) error {
	var in protocol.TaskSubmitData
	if json.Unmarshal(data, &in) != nil || uuid.Validate(in.RequestID) != nil {
		return status.Error(codes.InvalidArgument, "invalid task request id")
	}
	ack := protocol.TaskSubmittedData{
		RequestID: in.RequestID, // 回复对应的 WS 调用，与业务幂等编号分开。
	}
	var request dispatchpb.SubmitTaskRequest
	if protojson.Unmarshal(in.Request, &request) != nil {
		ack.Code = int32(codes.InvalidArgument)
		ack.ErrorMessage = "调度任务格式无效"
		return sendTaskSubmitted(ctx, conn, ack)
	}
	if request.TaskType == "APPLY_OPERATOR_MAINTENANCE" {
		return s.submitMaintenanceTask(ctx, conn, data) // 维护仍复用原任务库，单独核实分站和节点。
	}
	// 最多处理 5 秒；Task.Submit 内部沿用原有入库、节点在线检查和下发行为。
	taskCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	l := dispatchservicelogic.NewSubmitTaskLogic(taskCtx, s.svcCtx) // 只构造原任务Logic，下一行才执行原任务提交流程。
	response, err := l.SubmitTask(&request)
	if err != nil {
		ack.Code, ack.ErrorMessage = serviceTaskError(err)
		return sendTaskSubmitted(ctx, conn, ack)
	}
	ack.Response, err = protojson.Marshal(response)
	if err != nil {
		logx.WithContext(ctx).Errorw("编码 WS 调度任务回复失败", logx.Field("request_id", in.RequestID))
		ack.Code = int32(codes.Internal)
		ack.ErrorMessage = "调度任务回复失败，请按原请求编号查询"
	}
	return sendTaskSubmitted(ctx, conn, ack)
}

// serviceTaskError 保留原错误分类；未知内部错误不把数据库和连接细节返回客户端。
func serviceTaskError(err error) (int32, string) {
	code := status.Code(err)
	switch code {
	case codes.InvalidArgument, codes.NotFound, codes.AlreadyExists, codes.FailedPrecondition:
		return int32(code), status.Convert(err).Message()
	case codes.Unavailable:
		return int32(code), "节点离线或任务下发失败，请按原请求编号查询"
	case codes.Canceled, codes.DeadlineExceeded:
		return int32(code), "任务提交已超时或取消，请按原请求编号查询"
	default:
		return int32(codes.Internal), "调度任务提交失败，请按原请求编号查询"
	}
}

// sendTaskSubmitted 最多等待 5 秒返回提交结果，不作为 Agent 最终执行回执。
func sendTaskSubmitted(ctx context.Context, conn *coderws.Conn, ack protocol.TaskSubmittedData) error {
	data, err := json.Marshal(ack)
	if err != nil {
		return err
	}
	message, err := json.Marshal(protocol.Message{
		Type: protocol.MessageTypeTaskSubmitted, // 提交回复，与 task_result 区分。
		Data: data,                              // 原请求编号、Proto 响应和错误码。
	})
	if err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(writeCtx, coderws.MessageText, message)
}
