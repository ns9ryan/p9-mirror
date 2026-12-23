package dispatchws

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	coderws "github.com/coder/websocket"

	"oa.98ent.com/p9/platform-message/pkg/notice"
)

// Accepted 调度端的入库应答，不代表分站收到、保存或已读。
type Accepted struct {
	DeliveryNo   string `json:"delivery_no"`             // 原投递编号。
	MessageID    int64  `json:"message_id"`              // 原通知 ID。
	OperatorCode string `json:"operator_code"`           // 原接收分站编码。
	TaskNo       string `json:"task_no"`                 // 调度任务编号，入库成功时返回。
	Accepted     bool   `json:"accepted"`                // true 仅表示调度端已保存待处理任务。
	Retryable    bool   `json:"retryable"`               // false 表示参数或请求冲突，不应自动重试。
	ErrorMessage string `json:"error_message,omitempty"` // 通用错误，不包含内部数据库信息。
	Status       int64  `json:"status"`                  // 0待发、1待回执、2重试、3已保存、4失败、5过期；负数查询异常。
	ReceivedAt   int64  `json:"received_at"`             // 分站首次保存时间，只有状态3为正数。
}

type submitResult struct {
	data Accepted
	err  error
}

// Connected 返回是否已完成认证和版本确认；发送时仍需处理断线错误。
func (c *Client) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn != nil
}

// Submit 将单个分站通知交给调度端，最多等待 10 秒；不在内存中排队或自动重发。
func (c *Client) Submit(ctx context.Context, in notice.DispatchData) (Accepted, error) {
	data, err := json.Marshal(struct {
		Type string              `json:"type"`
		Data notice.DispatchData `json:"data"`
	}{
		Type: "notice_submit", // 服务提交通知，与原节点任务协议分开。
		Data: in,              // 已入库的单分站通知。
	})
	if err != nil || len(data) > 4<<20 {
		return Accepted{}, errors.New("通知编码失败或超过 4 MiB")
	}
	key := "notice_accepted:" + in.DeliveryNo
	conn, result, err := c.register(key) // 将投递编号登记到当前连接的等待表，先登记再写WS以免错过快速应答。
	if err != nil {
		return Accepted{}, err
	}
	defer c.unregister(key) // 无论成功、断线还是超时都移除本次等待，不删除数据库投递记录。
	sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// 实际写WS后等待调度受理应答；写失败无法判断对端是否入库，不能生成新投递编号重试。
	if err = conn.Write(sendCtx, coderws.MessageText, data); err != nil {
		return Accepted{}, errors.New("通知 WS 写入失败，是否入库未知，重试须沿用投递编号")
	}
	select {
	case <-sendCtx.Done():
		return Accepted{}, errors.New("等待调度入库应答超时或已取消")
	case received := <-result:
		if received.err != nil {
			return Accepted{}, received.err
		}
		ack := received.data
		if ack.MessageID != in.MessageID || ack.OperatorCode != in.OperatorCode ||
			(ack.Accepted && ack.TaskNo == "") {
			return Accepted{}, errors.New("调度入库应答与投递信息不匹配")
		}
		return ack, nil
	}
}

// register 登记当前等待者；同一客户端不能同时发送相同投递编号。
func (c *Client) register(deliveryNo string) (*coderws.Conn, chan submitResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil, nil, errors.New("调度 WS 未连接")
	}
	if deliveryNo == "" || c.pending[deliveryNo] != nil {
		return nil, nil, errors.New("投递编号为空或正在发送")
	}
	result := make(chan submitResult, 1)
	c.pending[deliveryNo] = result
	return c.conn, result, nil
}

// unregister 发送返回后释放等待者，迟到应答不再占用内存。
func (c *Client) unregister(deliveryNo string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, deliveryNo)
}

// handleAccepted 按消息类型和投递编号分发，迟到提交回复不能冒充结果查询回复。
func (c *Client) handleAccepted(data []byte) error {
	var message struct {
		Type string   `json:"type"` // 当前仅支持 notice_accepted。
		Data Accepted `json:"data"` // 调度端入库结果。
	}
	if json.Unmarshal(data, &message) != nil || (message.Type != "notice_accepted" && message.Type != "notice_status") {
		return errors.New("调度 WS 应答格式或类型无效")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if result := c.pending[message.Type+":"+message.Data.DeliveryNo]; result != nil {
		select {
		case result <- submitResult{data: message.Data}: // 投递到对应请求的等待者。
		default:
		}
	}
	return nil
}

// Query 查询调度持久化结果，断线或超时不推断丢失；不存在时才允许按原编号重新提交。
func (c *Client) Query(ctx context.Context, in notice.ReceiptData) (Accepted, error) {
	data, err := json.Marshal(struct {
		Type string             `json:"type"`
		Data notice.ReceiptData `json:"data"`
	}{
		Type: "notice_status_query", // 查询而非重建任务。
		Data: in,                    // 原投递和目标分站标识。
	})
	if err != nil {
		return Accepted{}, err
	}
	key := "notice_status:" + in.DeliveryNo
	conn, result, err := c.register(key) // 查询与提交使用不同前缀，迟到的受理应答不能冒充查询结果。
	if err != nil {
		return Accepted{}, err
	}
	defer c.unregister(key)
	queryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err = conn.Write(queryCtx, coderws.MessageText, data); err != nil {
		return Accepted{}, errors.New("通知结果查询写入失败")
	}
	select {
	case <-queryCtx.Done():
		return Accepted{}, errors.New("通知结果查询超时，等待下次确认")
	case received := <-result:
		if received.err != nil {
			return Accepted{}, received.err
		}
		ack := received.data
		if ack.MessageID != in.MessageID || ack.OperatorCode != in.OperatorCode ||
			(ack.Accepted && (ack.TaskNo == "" || ack.Status < 0 || ack.Status > 5)) {
			return Accepted{}, errors.New("通知查询结果与投递信息不匹配")
		}
		return ack, nil
	}
}

// disconnect 清理当前连接，立即唤醒等待者；任务仍由数据库保留并按原编号重试。
func (c *Client) disconnect(conn *coderws.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != conn {
		return
	}
	c.conn = nil
	for _, result := range c.pending {
		select {
		case result <- submitResult{err: errors.New("调度 WS 连接断开，入库结果待重试确认")}:
		default:
		}
	}
}
