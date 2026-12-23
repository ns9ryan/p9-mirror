package websocket

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/node-dispatch/rpc/internal/noticeconnection"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/protocol"
)

// handleNotice 复用原节点认证，独立接收通知回执，不修改原节点任务和活动时间。
func (s *Server) handleNotice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	// 只读取原节点表核实编码、密钥及启用状态，不新增节点或分站名单。
	authCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	data, err := s.authenticate(r.WithContext(authCtx)) // 复用原节点编码、密钥和启用状态校验，不新增逐分站账号。
	cancel()
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, errUnauthorized) {
			code = http.StatusUnauthorized
		} else {
			logx.WithContext(r.Context()).Errorw("通知WS节点认证失败", logx.Field("error", err))
		}
		http.Error(w, http.StatusText(code), code)
		return
	}
	conn, err := coderws.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	s.runNoticeConnection(conn, data.Code)
}

// runNoticeConnection 每个节点只登记一条通知连接，与原Agent任务连接互不替换。
func (s *Server) runNoticeConnection(conn *coderws.Conn, nodeCode string) {
	conn.SetReadLimit(4 << 10) // 只允许小型保存回执，不接受正文或任意任务。
	ctx, cancel := context.WithCancel(s.noticeCtx)
	defer cancel()
	if err := sendNoticeReady(ctx, conn, nodeCode); err != nil {
		return
	}
	connection := &noticeconnection.Connection{
		NodeCode: nodeCode, // 原节点认证核实的编码。
		Conn:     conn,     // 仅登记到通知连接表。
	}
	s.svcCtx.NoticeConnections.Register(connection) // 登记到节点通知专用内存表，不替换原运维连接。
	defer s.svcCtx.NoticeConnections.Unregister(connection)
	logger := logx.WithContext(ctx)
	logger.Infow("节点通知WS已连接", logx.Field("node_code", nodeCode))
	go runServiceHeartbeat(ctx, conn) // 复用30秒Ping和10秒Pong超时，不写原节点状态。
	if s.svcCtx.Config.NoticeDispatch.Enabled {
		resumeCtx, stop := context.WithTimeout(ctx, 5*time.Second) // 恢复任务最多5秒，失败不关闭已认证连接。
		err := s.svcCtx.Task.ResumeNotices(resumeCtx, nodeCode)    // 只恢复该节点离线通知，唤醒现有发送后台。
		stop()
		if err != nil {
			logger.Errorw("恢复节点离线通知失败，等待后台补查", logx.Field("error", err))
		}
	}
	s.readNoticeReceipts(ctx, conn, nodeCode)
	logger.Infow("节点通知WS已断开", logx.Field("node_code", nodeCode))
}

// sendNoticeReady 在5秒内确认节点和协议3，不表示任何业务数据已保存。
func sendNoticeReady(ctx context.Context, conn *coderws.Conn, nodeCode string) error {
	data, err := json.Marshal(protocol.NoticeReadyData{
		NodeCode:        nodeCode, // 认证通过的节点。
		ProtocolVersion: 3,        // 节点连接接收其所属分站的通知。
	})
	if err != nil {
		return err
	}
	message, err := json.Marshal(protocol.Message{
		Type: protocol.MessageTypeNoticeReady, // 通知连接确认。
		Data: data,                            // 不携带密钥或数据库信息。
	})
	if err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(writeCtx, coderws.MessageText, message)
}

// readNoticeReceipts 错误回执只影响当前消息；数据库失败留待调度超时补发。
func (s *Server) readNoticeReceipts(ctx context.Context, conn *coderws.Conn, nodeCode string) {
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var message struct {
			Type string                     `json:"type"` // 仅允许notice_receipt。
			Data protocol.NoticeReceiptData `json:"data"` // 当前尝试的保存结果。
		}
		if kind != coderws.MessageText || json.Unmarshal(data, &message) != nil ||
			message.Type != protocol.MessageTypeNoticeReceipt {
			logx.WithContext(ctx).Errorw("拒绝无效通知回执", logx.Field("node_code", nodeCode))
			continue
		}
		queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		// 交给业务层再次核对分站归属、下发节点和尝试编号，匹配后原子保存结果。
		err = s.svcCtx.Task.SaveNodeNoticeReceipt(queryCtx, nodeCode, message.Data)
		cancel()
		if err != nil {
			logx.WithContext(ctx).Errorw("保存节点通知回执失败，等待超时补发",
				logx.Field("delivery_no", message.Data.DeliveryNo), logx.Field("error", err))
		}
	}
}
