package connection

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-message/pkg/noticeevent"
)

// Manager 只管理当前API实例的浏览器连接，Redis把事件发给每个API实例。
type Manager struct {
	mu      sync.Mutex
	clients map[*subscriber]bool
	closed  bool
}

// subscriber 每个浏览器独立队列，多标签页不互相替换；慢连接断开后由前端补查。
type subscriber struct {
	operator string
	userID   int64
	events   chan noticeevent.Event
	done     chan struct{}
	stop     sync.Once
}

// NewManager 创建内存连接表，不查库或注册后端节点。
func NewManager() *Manager {
	return &Manager{
		clients: make(map[*subscriber]bool), // 独立API连接。
	}
}

// add 限制实例最多2000连接、同账号最多5个标签页，避免无界占用内存。
func (m *Manager) add(operator string, userID int64) (*subscriber, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for client := range m.clients {
		if client.operator == operator && client.userID == userID {
			count++
		}
	}
	if m.closed || count >= 5 || len(m.clients) >= 2000 {
		return nil, errors.New("通知连接数量达到上限")
	}
	client := &subscriber{
		operator: operator,                         // 来自Core认证结果。
		userID:   userID,                           // 当前管理员。
		events:   make(chan noticeevent.Event, 32), // 有界缓冲，溢出触发重连补查。
		done:     make(chan struct{}),              // 停止信号与事件队列分开。
	}
	m.clients[client] = true
	return client, nil
}

// remove 只清理当前连接，多标签页断开不影响其他连接。
func (m *Manager) remove(client *subscriber) {
	m.mu.Lock()
	delete(m.clients, client)
	client.stop.Do(func() { close(client.done) })
	m.mu.Unlock()
}

// Publish 不向浏览器广播其他分站信息；Redis重订阅后向已有连接提醒补查。
func (m *Manager) Publish(event noticeevent.Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for client := range m.clients {
		if event.Type != "sync_required" && event.OperatorCode != client.operator {
			continue
		}
		// 非阻塞写入该浏览器的有界队列；队列满则关闭连接，交由重连后HTTP补查。
		select {
		case client.events <- event:
		default:
			client.stop.Do(func() { close(client.done) })
		}
	}
}

// Close 服务退出关闭全部连接，队列不再接受业务事件。
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for client := range m.clients {
		client.stop.Do(func() { close(client.done) })
	}
}

// Identity 是握手前已核实身份，Check定期及发送前重查Core令牌和接口权限。
type Identity struct {
	OperatorCode string                      // 已认证本站。
	UserID       int64                       // 管理员ID。
	Check        func(context.Context) error // 撤销、过期或Core不可用时关闭连接。
}

// Serve WS仅发送提醒，不接收业务命令；队列溢出、权限失效或心跳失败时结束当前连接。
func (m *Manager) Serve(ctx context.Context, conn *websocket.Conn, identity Identity) error {
	client, err := m.add(identity.OperatorCode, identity.UserID) // 检查连接数上限并登记当前标签页，只操作内存。
	if err != nil {
		return err
	}
	defer m.remove(client)
	conn.SetReadLimit(1024)
	readCtx := conn.CloseRead(ctx) // 持续处理Ping/Pong；客户端业务消息会被拒绝。
	ready := noticeevent.Event{
		Type: "ready", // 首次连接成功后补查列表和未读数，不对应某条通知。
	}
	if err = writeEvent(readCtx, conn, ready); err != nil {
		return err
	}
	ticker := time.NewTicker(25 * time.Second) // 每25秒复核身份并主动Ping，退出时停止计时器。
	defer ticker.Stop()
	for {
		select {
		case <-readCtx.Done():
			return readCtx.Err()
		case <-client.done:
			return errors.New("通知连接已关闭，请重新连接并补查列表")
		case event := <-client.events:
			if event.IsMaintenance() {
				// 踢线前复核当前连接的原Token，避免旧事件误踢维护结束后重新登录的连接。
				stop, eventErr := sendMaintenance(readCtx, conn, identity, event)
				if eventErr != nil || stop {
					return eventErr
				}
				continue // 普通维护提醒不改变登录；有效新连接不会收到旧踢线事件。
			}
			// 每次推送前再次查Core，避免撤权或令牌过期后继续接收通知。
			if err = identity.Check(readCtx); err != nil {
				return err
			}
			if err = writeEvent(readCtx, conn, event); err != nil {
				return err
			}
		case <-ticker.C:
			if err = identity.Check(readCtx); err != nil {
				return err
			}
			pingCtx, cancel := context.WithTimeout(readCtx, 5*time.Second)
			err = conn.Ping(pingCtx)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}

// sendMaintenance 仅对已失效的连接发送踢线；身份不明时关闭连接，不发送强制退出消息。
func sendMaintenance(ctx context.Context, conn *websocket.Conn, identity Identity, event noticeevent.Event) (bool, error) {
	logout := event.Type == "maintenance_started" || event.Type == "force_logout"
	if logout {
		// 复用Logic的Core令牌和权限校验；使用当前WS的Token与来源IP，不读取浏览器后来更新的Cookie。
		err := identity.Check(ctx)
		if err == nil {
			return false, nil // Token仍有效，忽略旧踢线事件，避免前端据此清除新登录。
		}
		// 复用错误转换，兼容Core的gRPC认证错误和498过期码；超时或内部错误不能当作身份失效。
		code := response.FromError(err).Status
		if code != http.StatusUnauthorized && code != http.StatusForbidden && code != xerr.StatusTokenExpired {
			return true, err // 沿用原故障处理结束WS，后续重连须重新认证，不放行未知身份。
		}
	}
	// 已失效连接先收到退出提醒再关闭；提前提醒和手动结束只发送公开状态，不关闭连接。
	return logout, writeEvent(ctx, conn, event)
}

// writeEvent 发送通知ID或维护事件的时间、版本；正文由对应HTTP接口查询，写入最多5秒。
func writeEvent(ctx context.Context, conn *websocket.Conn, event noticeevent.Event) error {
	// 普通通知按notice_id鉴权查询；维护按event_id查询公开文案，并用当前状态排除已结束计划。
	data, err := json.Marshal(struct {
		Type string    `json:"type"`
		Data eventData `json:"data"`
	}{
		Type: event.Type, // ready与sync_required均要求补查列表及未读数。
		Data: eventData{
			NoticeID:    event.NoticeID,    // 0代表同步提醒，不代表某条通知。
			Maintenance: event.Maintenance, // 后台维护公开状态；普通通知省略该字段。
		},
	})
	if err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(writeCtx, websocket.MessageText, data)
}

// eventData 提供通知ID及可选维护摘要，不传其他站点、用户身份或维护正文。
type eventData struct {
	NoticeID    int64                    `json:"notice_id"`             // 0代表补查全部通知列表。
	Maintenance *noticeevent.Maintenance `json:"maintenance,omitempty"` // 维护事件的时间与版本。
}
