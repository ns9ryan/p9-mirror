package websocket

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode"

	coderws "github.com/coder/websocket"
	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/node-dispatch/rpc/ent"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/config"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/protocol"
)

// handleService 接受总站服务连接；使用独立配置认证，不查询或注册节点。
func (s *Server) handleService(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	serviceCode, ok := s.authenticateService(r) // 从配置账号及bcrypt密码核实服务身份，不信任消息自报身份。
	if !ok {
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
		return
	}
	conn, err := coderws.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(4 << 20) // 包含 20 种语言及 JSON 转义后的正文，最多 4 MiB。
	ctx, cancel := context.WithCancel(s.serviceCtx)
	defer cancel()
	logger := logx.WithContext(ctx)
	if err = sendServiceReady(ctx, conn, serviceCode); err != nil {
		logger.Errorw("发送服务连接确认失败", logx.Field("service_code", serviceCode))
		return
	}
	logger.Infow("服务 WebSocket 已连接", logx.Field("service_code", serviceCode))
	go runServiceHeartbeat(ctx, conn)
	// 按服务身份处理通知或任务提交；任务最终执行结果仍走原有回调。
	s.readServiceMessages(ctx, conn, serviceCode)
	logger.Infow("服务 WebSocket 已断开", logx.Field("service_code", serviceCode))
}

// 持续读取客户端发来的消息
// readServiceMessages 按服务身份分开处理消息，禁止通知服务提交通用节点任务。
func (s *Server) readServiceMessages(ctx context.Context, conn *coderws.Conn, serviceCode string) {
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var message protocol.Message
		if kind != coderws.MessageText || json.Unmarshal(data, &message) != nil {
			_ = conn.Close(coderws.StatusPolicyViolation, "unsupported service message")
			return
		}
		if err = s.handleServiceMessage(ctx, conn, serviceCode, message); err != nil {
			_ = conn.Close(coderws.StatusPolicyViolation, "service message failed")
			return // 应答断线后不推断任务失败，调用方保留原幂等编号查询。
		}
	}
}

// handleServiceMessage 只开放各服务对应的业务类型，原 Agent 消息不进入此入口。
func (s *Server) handleServiceMessage(ctx context.Context, conn *coderws.Conn, serviceCode string, message protocol.Message) error {
	if serviceCode == "platform-operator" && message.Type == protocol.MessageTypeTaskSubmit {
		return s.submitServiceTask(ctx, conn, message.Data)
	}
	if serviceCode == "platform-message" && message.Type == protocol.MessageTypeNoticeStatusQuery {
		return s.sendNoticeStatus(ctx, conn, message.Data)
	}
	if serviceCode != "platform-message" || message.Type != protocol.MessageTypeNoticeSubmit {
		return status.Error(codes.PermissionDenied, "unsupported service message")
	}
	var notice protocol.NoticeSubmitData
	if json.Unmarshal(message.Data, &notice) != nil {
		return status.Error(codes.InvalidArgument, "invalid notice")
	}
	// 先在调度通知表校验并保存任务，再回复受理结果；并不在此等待分站保存。
	return sendNoticeAccepted(ctx, conn, s.receiveNotice(ctx, notice))
}

// receiveNotice 限制数据库操作为 5 秒，内部错误只写日志，对调用方返回可重试的通用错误。
func (s *Server) receiveNotice(ctx context.Context, in protocol.NoticeSubmitData) protocol.NoticeAcceptedData {
	ack := protocol.NoticeAcceptedData{
		DeliveryNo:   in.DeliveryNo,   // 返回原编号，供发送方匹配请求。
		MessageID:    in.MessageID,    // 原通知 ID。
		OperatorCode: in.OperatorCode, // 原接收分站。
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result, err := s.svcCtx.Task.ReceiveNotice(queryCtx, in) // 复用通知任务的校验、去重与保存，不重复调用gRPC。
	if err == nil {
		ack.Accepted = true        // 仅表示调度保存成功。
		ack.TaskNo = result.TaskNo // 返回原有或新建任务编号。
		return ack
	}
	ack.Retryable = true
	switch status.Code(err) {
	case codes.InvalidArgument, codes.AlreadyExists:
		ack.Retryable = false
		ack.ErrorMessage = status.Convert(err).Message()
	case codes.NotFound, codes.FailedPrecondition:
		ack.ErrorMessage = status.Convert(err).Message()
	default:
		ack.ErrorMessage = "调度暂时无法保存通知，请稍后重试"
		logx.WithContext(ctx).Errorw("保存调度通知失败",
			logx.Field("delivery_no", in.DeliveryNo), logx.Field("error", err))
	}
	return ack
}

// sendNoticeAccepted 最多等待 5 秒发送调度入库结果，不能充当分站保存回执。
func sendNoticeAccepted(ctx context.Context, conn *coderws.Conn, ack protocol.NoticeAcceptedData) error {
	data, err := json.Marshal(ack)
	if err != nil {
		return err
	}
	message, err := json.Marshal(protocol.Message{
		Type: protocol.MessageTypeNoticeAccepted, // 调度入库结果。
		Data: data,                               // 与原投递编号对应的应答。
	})
	if err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(writeCtx, coderws.MessageText, message)
}

// authenticateService 核对账号密码；服务身份只从调度配置取得，重复账号或旧密钥认证均拒绝。
func (s *Server) authenticateService(r *http.Request) (string, bool) {
	username, password, ok := r.BasicAuth()
	if !ok || username == "" || len(username) > 64 || strings.Contains(username, ":") ||
		strings.IndexFunc(username, unicode.IsSpace) >= 0 ||
		password == "" || len(password) > 72 || strings.ContainsAny(password, "\r\n") {
		return "", false
	}
	var matched config.ServiceAccountConf
	count := 0
	for _, account := range s.svcCtx.Config.ServiceAccounts {
		if account.Username == username {
			matched = account
			count++
		}
	}
	if count != 1 || (matched.ServiceCode != "platform-message" && matched.ServiceCode != "platform-operator") {
		return "", false
	}
	// 将请求密码与唯一匹配账号的bcrypt哈希核对，认证成功后只使用配置绑定的服务编码。
	if bcrypt.CompareHashAndPassword([]byte(matched.PasswordHash), []byte(password)) != nil {
		return "", false
	}
	return matched.ServiceCode, true
}

// sendServiceReady 在认证通过后返回协议版本，写入最多等待 5 秒，不写数据库。
func sendServiceReady(ctx context.Context, conn *coderws.Conn, serviceCode string) error {
	data, err := json.Marshal(protocol.ServiceReadyData{
		ServiceCode:     serviceCode,                 // 认证通过的服务编码。
		ProtocolVersion: serviceVersion(serviceCode), // 通知使用2，operator保持原协议1。
	})
	if err != nil {
		return err
	}
	message, err := json.Marshal(protocol.Message{
		Type: protocol.MessageTypeServiceReady, // 连接确认，不是通知回执。
		Data: data,                             // 服务身份和协议版本。
	})
	if err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(writeCtx, coderws.MessageText, message)
}

// serviceVersion 仅升级通知协议，不改变operator的原连接确认。
func serviceVersion(serviceCode string) int {
	if serviceCode == "platform-message" {
		return 2
	}
	return 1
}

// sendNoticeStatus 查询已保存状态；无记录明确返回可重新提交，内部故障仅返回通用原因。
func (s *Server) sendNoticeStatus(ctx context.Context, conn *coderws.Conn, data json.RawMessage) error {
	var in protocol.NoticeStatusQuery
	if json.Unmarshal(data, &in) != nil {
		return status.Error(codes.InvalidArgument, "通知查询格式无效")
	}
	ack := protocol.NoticeAcceptedData{
		DeliveryNo:   in.DeliveryNo,   // 原投递编号。
		MessageID:    in.MessageID,    // 原通知ID。
		OperatorCode: in.OperatorCode, // 原目标分站。
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	row, err := s.svcCtx.Task.NoticeStatus(queryCtx, in) // 只读调度任务的持久化结果，未命中与查询失败分别返回。
	cancel()
	if err == nil {
		ack.Accepted = true
		ack.TaskNo = row.TaskNo
		ack.Status = row.Status
		ack.ErrorMessage = row.LastError
		if row.ReceivedAt != nil {
			ack.ReceivedAt = row.ReceivedAt.UnixMilli()
		}
	} else if ent.IsNotFound(err) {
		ack.Retryable = true
		ack.Status = -1 // 记录不存在，允许按原编号重新提交。
	} else {
		ack.Retryable = true
		ack.Status = -2 // 查询失败，不代表原任务不存在。
		ack.ErrorMessage = "调度暂时无法查询通知结果"
		logx.WithContext(ctx).Errorw("查询调度通知结果失败", logx.Field("error", err))
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return err
	}
	message, err := json.Marshal(protocol.Message{
		Type: protocol.MessageTypeNoticeStatus, // 持久化投递进度。
		Data: payload,                          // 不含正文和凭据。
	})
	if err != nil {
		return err
	}
	writeCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	return conn.Write(writeCtx, coderws.MessageText, message)
}

// runServiceHeartbeat 每 30 秒检查一次，10 秒未收到 Pong 就断开，由客户端重连。
func runServiceHeartbeat(ctx context.Context, conn *coderws.Conn) {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(ctx, heartbeatTimeout)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				_ = conn.CloseNow()
				return
			}
		}
	}
}
