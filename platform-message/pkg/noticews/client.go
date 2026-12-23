// Package noticews 提供分站通知接收端连接调度服务的客户端，不接入总站服务启动。
package noticews

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	coderws "github.com/coder/websocket"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/platform-message/pkg/notice"
)

var instancePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Handler 为原接收入口；返回nil仍不能代替带首次保存时间的正式回执。
type Handler func(context.Context, notice.DispatchData) error

// ReceiptHandler 返回分站RPC核实的保存结果；临时错误应返回可重试失败回执。
type ReceiptHandler func(context.Context, notice.DispatchData) notice.ReceiptData

// Config 定义节点通知身份；复用Agent节点认证，一条连接接收该节点所属分站的通知。
type Config struct {
	URL           string         // 调度的 ws/wss 地址，路径必须为 /ws/notice。
	NodeCode      string         // 原节点编码，最多64个字符。
	AuthSecret    string         // 原节点认证密钥明文，不写日志。
	OnNotice      Handler        // 旧处理入口不确认保存，协议3必须使用OnReceive返回保存回执。
	OnReceive     ReceiptHandler // 正式接收入口，返回原编号和首次保存时间。
	MaxAttempts   int            `json:",optional"` // 连续连接失败的最大尝试次数，非正值使用5。
	RetryInterval int64          `json:",optional"` // 重连间隔毫秒数，非正值使用5000。
}

// Client 维护连接和心跳，把分站RPC核实的结果作为保存回执返回，不自行写库。
type Client struct {
	config Config
}

// NewClient 检查配置，不建立连接，也不读写数据库。
func NewClient(c Config) (*Client, error) {
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 5
	}
	if c.RetryInterval <= 0 {
		c.RetryInterval = 5000
	}
	if err := validateURL(c.URL); err != nil {
		return nil, err
	}
	if !validIdentity(c.NodeCode) {
		return nil, errors.New("通知 WS 节点编码无效")
	}
	if c.AuthSecret == "" || strings.TrimSpace(c.AuthSecret) != c.AuthSecret ||
		strings.ContainsAny(c.AuthSecret, "\r\n") {
		return nil, errors.New("通知 WS 密钥不能为空、带首尾空白或包含换行")
	}
	return &Client{
		config: c, // 已校验的节点身份，不包含新的服务依赖。
	}, nil
}

// validateURL 限定独立通知入口，密钥只通过请求头传递。
func validateURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil {
		return errors.New("通知 WS 地址无效")
	}
	if (parsed.Scheme != "ws" && parsed.Scheme != "wss") || parsed.Host == "" || parsed.User != nil {
		return errors.New("通知 WS 须使用 ws/wss 地址，不能包含凭证")
	}
	if parsed.Path != "/ws/notice" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("通知 WS 路径须为 /ws/notice，不能包含查询参数或片段")
	}
	return nil
}

// validIdentity 限制节点及通知分站编码，拒绝空白、无效UTF-8和请求头控制字符。
func validIdentity(code string) bool {
	if code == "" || strings.TrimSpace(code) != code || !utf8.ValidString(code) {
		return false
	}
	if utf8.RuneCountInString(code) > 64 || strings.ContainsAny(code, "\x00\r\n") {
		return false
	}
	return true
}

// Run 后台保持连接；认证成功后清零失败次数，连续失败达到配置上限后停止，重启后重新尝试。
// 重试等待可被ctx取消，不阻止服务监听；断线重连间隔和最大尝试次数来自配置。
func (c *Client) Run(ctx context.Context) {
	failures := 0
	for ctx.Err() == nil {
		// 尝试握手并读取业务消息；返回值区分从未认证成功与认证后断线。
		connected, err := c.runConnection(ctx)
		if ctx.Err() != nil {
			return
		}
		// 只有完成身份和协议确认才清零连续连接失败数，业务投递次数另行保存在数据库。
		if connected {
			failures = 0
		} else {
			failures++
		}
		logx.WithContext(ctx).Errorw("分站通知 WS连接结束",
			logx.Field("consecutive_failures", failures), logx.Field("max_attempts", c.config.MaxAttempts),
			logx.Field("error", err))
		if failures >= c.config.MaxAttempts {
			logx.WithContext(ctx).Error("分站通知 WS连续连接失败已达配置上限，停止重试；修复配置或依赖后重启服务")
			return
		}
		// 按配置的毫秒间隔等待重连，服务退出可提前取消，不忙循环或阻塞原监听。
		timer := time.NewTimer(time.Duration(c.config.RetryInterval) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// runConnection 握手和身份确认分别最多等待 5 秒，持续读取以自动响应服务端 Ping。
func (c *Client) runConnection(ctx context.Context) (bool, error) {
	header := make(http.Header)
	header.Set("X-Node-Code", c.config.NodeCode) // 使用原agent节点编码，不再逐分站配置身份。
	header.Set("Authorization", "Bearer "+c.config.AuthSecret)
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	conn, response, err := coderws.Dial(dialCtx, c.config.URL, &coderws.DialOptions{
		HTTPHeader: header, // 复用节点认证，但不连接原任务入口/ws/node。
	})
	cancel()
	if err != nil {
		if response != nil && response.StatusCode == http.StatusUnauthorized {
			return false, errors.New("通知 WS 认证失败，请核对节点编码、节点密钥和启用状态")
		}
		return false, errors.New("通知 WS 连接失败，请核对地址、网络及 TLS 配置")
	}
	defer conn.CloseNow()
	conn.SetReadLimit(4 << 20) // 与调度端一致，正文消息最多4 MiB。
	// WS升级成功还不代表可用，先核对服务端确认的身份及协议版本。
	if err = c.readReady(ctx, conn); err != nil {
		return false, err
	}
	logx.WithContext(ctx).Infow("分站通知 WS 已连接",
		logx.Field("node_code", c.config.NodeCode))
	for {
		kind, data, readErr := conn.Read(ctx)
		if readErr != nil {
			return true, errors.New("通知 WS 连接已关闭")
		}
		receipt, handleErr := c.handleNotice(ctx, kind, data) // 校验下发消息并调用agent保存回调，完成后才生成回执。
		if handleErr != nil {
			logx.WithContext(ctx).Errorw("跳过无效通知消息", logx.Field("error", handleErr))
			continue
		}
		// 将保存结果和本次下发编号回传node-dispatch；回执写失败由调度按原投递编号补发。
		if err = sendReceipt(ctx, conn, receipt); err != nil {
			return true, errors.New("通知保存回执写入失败，等待调度按原编号重发")
		}
	}
}

// handleNotice 核对分站和正文格式后调用保存入口；分站节点归属由调度下发和回执时核对。
func (c *Client) handleNotice(ctx context.Context, kind coderws.MessageType, data []byte) (*receiptMessage, error) {
	var message struct {
		Type      string              `json:"type"`       // 当前只接受notice_deliver。
		Data      notice.DispatchData `json:"data"`       // 已保存通知的原始快照。
		AttemptID string              `json:"attempt_id"` // 当前下发编号，回执原样返回。
	}
	if kind != coderws.MessageText || json.Unmarshal(data, &message) != nil || message.Type != "notice_deliver" {
		return nil, errors.New("通知 WS 消息格式或类型无效")
	}
	in := message.Data
	if !validIdentity(in.OperatorCode) || in.MessageID <= 0 ||
		!instancePattern.MatchString(in.DeliveryNo) || !instancePattern.MatchString(message.AttemptID) {
		return nil, errors.New("通知 WS 目标身份或下发编号无效")
	}
	receipt := &receiptMessage{
		AttemptID: message.AttemptID, // 只确认当前下发尝试。
		ReceiptData: notice.ReceiptData{
			MessageID:    in.MessageID,    // 原通知ID。
			DeliveryNo:   in.DeliveryNo,   // 原投递编号。
			OperatorCode: in.OperatorCode, // 调度按已认证节点的归属下发。
			ErrorMessage: "通知正文校验失败",      // 参数错误不盲目重试。
		},
	}
	if in.SenderID <= 0 || in.OperatorID <= 0 || in.SentAt <= 0 || in.Maintenance != nil {
		return receipt, nil
	}
	if in.OperatorMaintenance != nil {
		return receipt, nil
	} // 普通通知不能夹带维护操作。
	// 复用通知校验，不检查创建时间；正文传输的过期时间由接收时单独核对。
	if _, _, err := notice.PrepareCreate(notice.CreateRequest{
		RequestNo: in.DeliveryNo, // 投递编号使用同样的1～64位格式。
		Type:      in.Type,       // 当前只接官方通知。
		Receivers: notice.ReceiverScope{
			OperatorIDs: []int64{in.OperatorID}, // 单个目标分站。
		},
		Titles:    in.Titles,    // 校验语言和标题长度，保留原文。
		Contents:  in.Contents,  // 校验正文及语言对应关系。
		ExpiresAt: in.ExpiresAt, // Unix毫秒，0永久有效。
	}); err != nil {
		return receipt, nil
	}
	// 校验完成后共用保存及回执处理；过期通知仍交RPC核对原结果，不在此误判失败。
	return c.receiveNotice(ctx, in, receipt)
}

// receiveNotice 共用agent保存回调和回执核对；客户端不写库，成功只表示对端确认保存。
func (c *Client) receiveNotice(ctx context.Context, in notice.DispatchData, receipt *receiptMessage) (*receiptMessage, error) {
	if c.config.OnReceive == nil {
		receipt.Retryable = true
		receipt.ErrorMessage = "未配置通知保存回执处理入口"
		return receipt, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second) // 单次保存最多10秒，退出随ctx取消。
	defer cancel()
	result := c.config.OnReceive(callCtx, in) // agent调用分站消息RPC，原投递编号不变。
	if !validReceipt(in, result) {
		receipt.Retryable = true
		receipt.ErrorMessage = "分站保存回执与通知不匹配"
		return receipt, nil
	}
	receipt.ReceiptData = result // 保留首次保存时间及失败重试标记，不代表浏览器收到或通知已读。
	return receipt, nil
}

// validReceipt 核对保存结果归属和时间，不能把失败结果或其他通知冒充成功。
func validReceipt(in notice.DispatchData, result notice.ReceiptData) bool {
	if result.MessageID != in.MessageID || result.DeliveryNo != in.DeliveryNo || result.OperatorCode != in.OperatorCode {
		return false
	}
	if !result.Success {
		return result.ReceivedAt == 0
	}
	return !result.Retryable && result.ReceivedAt > 0 && result.ReceivedAt <= time.Now().Add(time.Minute).UnixMilli()
}

// receiptMessage 不改变通知正文，只在回执中附带当前下发编号。
type receiptMessage struct {
	AttemptID          string `json:"attempt_id"` // 当前下发编号。
	notice.ReceiptData        // 原通知标识和分站保存结果。
}

// sendReceipt 写失败才结束连接；业务失败也发送回执，调度负责持久化和重试。
func sendReceipt(ctx context.Context, conn *coderws.Conn, receipt *receiptMessage) error {
	data, err := json.Marshal(struct {
		Type string          `json:"type"`
		Data *receiptMessage `json:"data"`
	}{
		Type: "notice_receipt", // 分站保存结果。
		Data: receipt,          // 包含本次下发编号。
	})
	if err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(writeCtx, coderws.MessageText, data)
}

// readReady 确认节点身份和协议3，不向仍按逐分站认证的旧调度报告可用。
func (c *Client) readReady(ctx context.Context, conn *coderws.Conn) error {
	var message struct {
		Type string `json:"type"` // 必须为 notice_ready。
		Data struct {
			NodeCode        string `json:"node_code"`        // 认证节点。
			ProtocolVersion int    `json:"protocol_version"` // 当前只接受3。
		} `json:"data"` // 通知连接确认，不是业务保存回执。
	}
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	kind, data, err := conn.Read(readCtx)
	if err != nil || kind != coderws.MessageText || json.Unmarshal(data, &message) != nil {
		return errors.New("通知 WS 未返回有效连接确认")
	}
	if message.Type != "notice_ready" || message.Data.NodeCode != c.config.NodeCode ||
		message.Data.ProtocolVersion != 3 {
		return errors.New("通知 WS 连接确认的身份或协议版本不匹配")
	}
	return nil
}
