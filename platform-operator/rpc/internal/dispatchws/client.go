// Package dispatchws 维护分站管理服务到调度服务的 WS 连接，支持提交任务并等待提交结果。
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

// Config 调度连接配置，默认关闭，不替换原有 gRPC 调用。
type Config struct {
	Enabled       bool   `json:",optional"` // true 开启后台连接，默认 false。
	URL           string `json:",optional"` // ws/wss 地址，路径为 /ws/service。
	ServiceCode   string `json:",optional"` // 预期服务身份，固定为 platform-operator，不作为认证凭据。
	Username      string `json:",optional"` // 调度端登记的独立连接账号，不与通知服务共用。
	Password      string `json:",optional"` // 连接密码，1～72 字节，不写日志；线上使用 wss。
	MaxAttempts   int    `json:",optional"` // 连续连接失败的最大尝试次数，非正值使用5。
	RetryInterval int64  `json:",optional"` // 重连间隔毫秒数，非正值使用5000。
}

// Client 维护连接和在途请求；任务保存与下发复用调度端原有逻辑。
type Client struct {
	config  Config
	mu      sync.Mutex
	conn    *coderws.Conn
	pending map[string]*pendingSubmit
}

// NewClient 校验配置；调用方记录错误并继续启动原 RPC 服务。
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
	if c.ServiceCode != "platform-operator" {
		return nil, errors.New("调度 WS 服务编码须为 platform-operator")
	}
	if c.Username == "" || len(c.Username) > 64 || strings.Contains(c.Username, ":") ||
		strings.IndexFunc(c.Username, unicode.IsSpace) >= 0 {
		return nil, errors.New("调度 WS 账号须为 1～64 字节，不能包含空白或冒号")
	}
	if c.Password == "" || len(c.Password) > 72 || strings.ContainsAny(c.Password, "\r\n") {
		return nil, errors.New("调度 WS 密码须为 1～72 字节且不能包含换行")
	}
	return &Client{
		config:  c,                               // 校验后的独立连接配置，不输出密码。
		pending: make(map[string]*pendingSubmit), // 仅保存当前等待回复的请求，最多 128 条。
	}, nil
}

// validateURL 限制调度连接协议和入口，账号密码只由请求头传递。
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

// runConnection 握手最多等待 5 秒，连接确认后持续读取以自动响应调度端 Ping。
func (c *Client) runConnection(ctx context.Context) (bool, error) {
	header := make(http.Header)
	// 按 Basic Auth 发送账号和原密码；仅通过 wss 保护传输，日志不记录密码。
	credentials := base64.StdEncoding.EncodeToString([]byte(c.config.Username + ":" + c.config.Password))
	header.Set("Authorization", "Basic "+credentials)
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	conn, response, err := coderws.Dial(dialCtx, c.config.URL, &coderws.DialOptions{
		HTTPHeader: header, // 独立服务身份，仅连接 /ws/service。
	})
	cancel()
	if err != nil {
		if response != nil && response.StatusCode == http.StatusUnauthorized {
			return false, errors.New("调度 WS 认证失败，请核对账号和密码")
		}
		return false, errors.New("调度 WS 连接失败，请核对地址、网络及 TLS 配置")
	}
	defer conn.CloseNow()
	conn.SetReadLimit(4 << 20) // 与调度服务一致，单条消息最多 4 MiB。
	// WS升级成功还不代表可用，先核对服务端确认的身份及协议版本。
	if err = c.readReady(ctx, conn); err != nil {
		return false, err
	}
	logx.WithContext(ctx).Infow("调度 WS 已连接", logx.Field("service_code", c.config.ServiceCode))
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	defer c.disconnect(conn)
	// Read 处理提交回复并自动响应 Ping；任务最终执行结果仍走原有回调。
	for {
		kind, data, readErr := conn.Read(ctx)
		if readErr != nil {
			return true, errors.New("调度 WS 连接已关闭")
		}
		if kind != coderws.MessageText {
			return true, errors.New("调度 WS 返回了非文本消息")
		}
		if err = c.handleSubmitted(data); err != nil {
			return true, err
		}
	}
}

// readReady 核对服务身份和协议版本，5 秒未确认或内容不匹配则断开重连。
func (c *Client) readReady(ctx context.Context, conn *coderws.Conn) error {
	var message struct {
		Type string `json:"type"` // 首条消息必须为 service_ready。
		Data struct {
			ServiceCode     string `json:"service_code"`     // 调度确认的服务身份。
			ProtocolVersion int    `json:"protocol_version"` // 当前只接受版本 1。
		} `json:"data"` // 连接确认内容。
	}
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	kind, data, err := conn.Read(readCtx)
	if err != nil {
		return errors.New("调度 WS 未返回连接确认")
	}
	if kind != coderws.MessageText || json.Unmarshal(data, &message) != nil {
		return errors.New("调度 WS 连接确认格式无效")
	}
	if message.Type != "service_ready" || message.Data.ServiceCode != c.config.ServiceCode ||
		message.Data.ProtocolVersion != 1 {
		return errors.New("调度 WS 连接确认的身份或协议版本不匹配")
	}
	return nil
}
