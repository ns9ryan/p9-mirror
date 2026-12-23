// Package noticeconnection 管理节点通知专用连接，与原Agent任务连接分开。
package noticeconnection

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	coderws "github.com/coder/websocket"

	"oa.98ent.com/p9/node-dispatch/rpc/internal/protocol"
)

// ErrNoticeOffline 表示目标节点当前没有通知连接。
var ErrNoticeOffline = errors.New("notice client offline")

// Connection 保存原节点认证核实的身份，不写入原Agent连接表。
type Connection struct {
	NodeCode string        // 认证通过的节点编码。
	Conn     *coderws.Conn // 通知专用 WS 连接。
}

// Delivery 定义一次通知下发，不修改已保存的正文快照。
type Delivery struct {
	NodeCode  string          // 按已有分站节点关系查到的接收节点。
	AttemptID string          // 本次下发编号。
	Payload   json.RawMessage // 原始通知正文。
}

// SendNotice 选定节点后先持久化下发身份，再向同一连接写入；不在失败后切换节点。
func (m *Manager) SendNotice(ctx context.Context, delivery Delivery, prepare func(string) error) error {
	connection, ok := m.Get(delivery.NodeCode) // 只读取内存中已认证的通知连接，目标节点已由业务层核对。
	if !ok {
		return ErrNoticeOffline
	}
	data, err := json.Marshal(struct {
		Type      string          `json:"type"`
		Data      json.RawMessage `json:"data"`
		AttemptID string          `json:"attempt_id"`
	}{
		Type:      protocol.MessageTypeNoticeDeliver, // 正文下发。
		Data:      delivery.Payload,                  // 原通知快照不变。
		AttemptID: delivery.AttemptID,                // 本次重试独立编号。
	})
	if err != nil || len(data) > 4<<20 {
		return errors.New("通知 WS 编码失败或超过4 MiB")
	}
	// 调用业务回调先持久化本次下发身份；失败不得写WS，防止没有可核对回执的任务被发送。
	if err = prepare(connection.NodeCode); err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return connection.Conn.Write(writeCtx, coderws.MessageText, data) // 最多5秒写网络，成功仅代表写入连接。
}

// Manager 按节点保存本进程通知连接，不与原Agent任务共用连接表。
type Manager struct {
	mu          sync.RWMutex
	connections map[string]*Connection
}

// NewManager 创建空的通知连接表，不读写数据库。
func NewManager() *Manager {
	return &Manager{
		connections: make(map[string]*Connection), // 每个节点一条通知连接。
	}
}

// Register 同节点重连时替换旧通知连接，不影响原节点任务连接。
func (m *Manager) Register(connection *Connection) {
	m.mu.Lock()
	old := m.connections[connection.NodeCode]
	m.connections[connection.NodeCode] = connection // 替换此节点旧通知连接，旧连接随后单独关闭。
	m.mu.Unlock()
	if old != nil && old != connection {
		_ = old.Conn.CloseNow()
	}
}

// Unregister 只删除对应连接，旧连接退出不会误删重连后的新连接。
func (m *Manager) Unregister(connection *Connection) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.connections[connection.NodeCode] != connection {
		return
	}
	delete(m.connections, connection.NodeCode)
}

// Get 根据节点编码取得通知连接；分站节点关系由调度业务核对。
func (m *Manager) Get(nodeCode string) (*Connection, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	connection, ok := m.connections[nodeCode]
	return connection, ok
}

// DisconnectAll 清空通知连接表并立即关闭连接，不影响 Agent 连接。
func (m *Manager) DisconnectAll() {
	m.mu.Lock()
	connections := make([]*Connection, 0)
	for _, connection := range m.connections {
		connections = append(connections, connection)
	}
	clear(m.connections)
	m.mu.Unlock()
	for _, connection := range connections {
		_ = connection.Conn.CloseNow()
	}
}
