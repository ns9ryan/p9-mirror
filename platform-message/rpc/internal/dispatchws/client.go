// Package dispatchws 维护通知服务到调度服务的连接，发送通知并等待调度入库应答。
package dispatchws

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	coderws "github.com/coder/websocket"
	"github.com/zeromicro/go-zero/core/logx"
)

// Config 服务连接配置；未启用时不创建连接，不新增启动依赖。
type Config struct {
	Enabled       bool   `json:",optional"` // true 开启后台连接，默认 false。
	URL           string `json:",optional"` // 调度服务的 ws:// 或 wss:// 地址，路径为 /ws/service。
	ServiceCode   string `json:",optional"` // 预期服务身份，固定为 platform-message，不作为认证凭据。
	Username      string `json:",optional"` // 调度端登记的独立连接账号。
	Password      string `json:",optional"` // 连接密码，1～72 字节，不写日志；线上使用 wss。
	MaxAttempts   int    `json:",optional"` // 连续连接失败的最大尝试次数，非正值使用5。
	RetryInterval int64  `json:",optional"` // 重连间隔毫秒数，非正值使用5000。
}

// Client 通知服务专用 WS 客户端，可与同一服务的其他实例分别建立连接。
type Client struct {
	config  Config
	mu      sync.Mutex
	conn    *coderws.Conn
	pending map[string]chan submitResult
	changes chan struct{} // 连接就绪时合并通知发送后台，不承载业务数据。
}

// NewClient 校验连接参数；错误交给调用方记录，不退出 RPC 服务。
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
	c.ServiceCode = strings.TrimSpace(c.ServiceCode)
	if c.ServiceCode != "platform-message" {
		return nil, errors.New("调度 WS 服务编码须为 platform-message")
	}
	if c.Username == "" || len(c.Username) > 64 || strings.Contains(c.Username, ":") ||
		strings.IndexFunc(c.Username, unicode.IsSpace) >= 0 {
		return nil, errors.New("调度 WS 账号须为 1～64 字节，不能包含空白或冒号")
	}
	if c.Password == "" || len(c.Password) > 72 || strings.ContainsAny(c.Password, "\r\n") {
		return nil, errors.New("调度 WS 密码须为 1～72 字节且不能包含换行")
	}
	return &Client{
		config:  c,                                  // 经过校验的连接配置，日志中不输出密码。
		changes: make(chan struct{}, 1),             // 连接恢复立即触发检查。
		pending: make(map[string]chan submitResult), // 仅保存当前连接等待中的调度应答。
	}, nil
}

// validateURL 限制连接协议和入口；账号密码仅通过请求头传递，不放进地址。
func validateURL(value string) error {
	u, err := url.Parse(value)
	if err != nil || u == nil {
		return errors.New("调度 WS 地址无效")
	}
	if (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" || u.User != nil ||
		u.Path != "/ws/service" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("调度 WS 地址须使用 ws/wss，路径为 /ws/service，不能含凭证或查询参数")
	}
	return nil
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
		logx.WithContext(ctx).Errorw("调度 WS连接结束",
			logx.Field("consecutive_failures", failures), logx.Field("max_attempts", c.config.MaxAttempts),
			logx.Field("error", err))
		if failures >= c.config.MaxAttempts {
			logx.WithContext(ctx).Error("调度 WS连续连接失败已达配置上限，停止重试；修复配置或依赖后重启服务")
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

// runConnection 最多等待 5 秒握手；认证后持续读取，处理调度端的 Ping/Pong。
func (c *Client) runConnection(ctx context.Context) (bool, error) {
	header := make(http.Header)
	// 按 Basic Auth 发送账号和原密码；仅通过 wss 保护传输，日志不记录密码。
	credentials := base64.StdEncoding.EncodeToString([]byte(c.config.Username + ":" + c.config.Password))
	header.Set("Authorization", "Basic "+credentials)
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	conn, response, err := coderws.Dial(dialCtx, c.config.URL, &coderws.DialOptions{
		HTTPHeader: header, // 使用独立服务身份，不能连接 /ws/node。
	})
	cancel()
	if err != nil {
		// 不输出 Dial 原始错误或响应正文，避免带出目标地址中的配置内容。
		if response != nil && response.StatusCode == http.StatusUnauthorized {
			return false, errors.New("调度 WS 认证失败，请核对账号和密码")
		}
		return false, errors.New("调度 WS 连接失败，请核对地址、网络及 TLS 配置")
	}
	defer conn.CloseNow()
	conn.SetReadLimit(4 << 20)
	// WS升级成功还不代表可用，先核对服务端确认的身份及协议版本。
	if err = c.readReady(ctx, conn); err != nil {
		return false, err
	}
	logx.WithContext(ctx).Infow("调度 WS 已连接", logx.Field("service_code", c.config.ServiceCode))
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	select {
	case c.changes <- struct{}{}:
	default:
	} // 认证并登记连接后才唤醒，不改变原有重连次数。
	defer c.disconnect(conn)
	for {
		kind, data, readErr := conn.Read(ctx)
		if readErr != nil {
			return true, errors.New("调度 WS 连接已关闭")
		}
		if kind != coderws.MessageText {
			return true, errors.New("调度 WS 返回了非文本消息")
		}
		if err = c.handleAccepted(data); err != nil {
			logx.WithContext(ctx).Errorw("跳过无效调度回复", logx.Field("error", err))
		}
	}
}

// readReady 核对服务身份和协议版本，5 秒未确认或协议不匹配则断开重连。
func (c *Client) readReady(ctx context.Context, conn *coderws.Conn) error {
	var message struct {
		Type string `json:"type"` // 首条消息必须为 service_ready。
		Data struct {
			ServiceCode     string `json:"service_code"`     // 调度端确认的调用服务身份。
			ProtocolVersion int    `json:"protocol_version"` // 当前只接受版本2，支持持久化结果查询。
		} `json:"data"` // 连接确认内容。
	}
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	kind, data, err := conn.Read(readCtx)
	if err != nil {
		return errors.New("调度 WS 未返回连接确认")
	}
	if kind != coderws.MessageText || json.Unmarshal(data, &message) != nil ||
		message.Type != "service_ready" || message.Data.ServiceCode != c.config.ServiceCode ||
		message.Data.ProtocolVersion != 2 {
		return errors.New("调度 WS 连接确认的身份或协议版本不匹配")
	}
	return nil
}

// Changes 只提供本实例连接就绪信号；发送后台收到后仍核对数据库的重试期限。
func (c *Client) Changes() <-chan struct{} {
	if c == nil {
		return nil
	}
	return c.changes
}
