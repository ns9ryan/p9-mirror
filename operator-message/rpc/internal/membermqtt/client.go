// Package membermqtt 负责会员通知的MQTT连接与提醒发布，不查询或修改通知数据库。
package membermqtt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// Config 可选MQTT配置；New只校验，Run才发起网络连接。
type Config struct {
	Enabled        bool   `json:",optional"`  // 默认关闭；关闭时不创建客户端。
	Broker         string `json:",optional"`  // TCP/TLS或WS/WSS入口，不能在地址中嵌入凭据。
	ClientID       string `json:",optional"`  // 实例名前缀，自动追加随机ID避免多进程互相踢下线。
	Username       string `json:",optional"`  // 仅服务发布账号，不能交给会员前端。
	Password       string `json:",optional"`  // 与专用 Broker 动态安全插件中的发布账号配对。
	ConnectTimeout int64  `json:",optional"`  // 每次连接毫秒数，默认3000，范围100～30000。
	PublishTimeout int64  `json:",optional"`  // 等待Broker确认毫秒数，默认3000，范围100～30000。
	RetryInterval  int64  `json:",optional"`  // 每次连接失败或断线后的等待毫秒数，默认5000，范围100～60000。
	MaxRetries     int    `json:",default=5"` // 首次之外最多重试次数，0～100；0不重试，连接成功后清零。
}

// Client 管理RPC后台的会员MQTT发布连接；创建请求只保存，发送后台独立调用Publish。
type Client struct {
	config  Config        // 校验后的配置副本，不记录密码。
	id      string        // 当前进程独立的MQTT ClientID。
	logger  logx.Logger   // 当前组件日志，不记录报文或认证内容。
	mu      sync.RWMutex  // 只保护当前连接指针，不代表数据库事务。
	current mqtt.Client   // 只有连接成功后才供发布使用。
	changes chan struct{} // Broker连接就绪后唤醒发送，不增加重连后台。
	running atomic.Bool   // 一个组件实例只允许运行一次后台连接循环。
}

// reminder 只让会员端补查通知，不通过MQTT发送标题、正文或登录信息。
type reminder struct {
	Type         string `json:"type"`          // 固定member_notice_created，允许按通知ID去重。
	OperatorCode string `json:"operator_code"` // 已认证业务流程提供的所属分站。
	MemberID     int64  `json:"member_id"`     // 本站CRM会员ID。
	NoticeID     int64  `json:"notice_id"`     // 本站会员通知主键，不是总站官方通知ID。
}

var operatorPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ErrNotConnected 表示尚未向Paho提交发布，调用方可不消耗本次业务尝试次数。
var ErrNotConnected = errors.New("会员MQTT暂未连接，未安排离线发布")

// New 校验可选配置并构造客户端，不等待Broker、不创建后台任务、不发送数据。
func New(config Config) (*Client, error) {
	if !config.Enabled {
		return nil, nil
	}
	if err := normalizeConfig(&config); err != nil {
		return nil, err
	}
	return &Client{
		changes: make(chan struct{}, 1),                   // 合并连接恢复信号。
		config:  config,                                   // 拷贝配置，不改变调用方字段。
		id:      config.ClientID + "-" + uuid.NewString(), // 多实例使用不同ClientID。
		logger:  logx.WithContext(context.Background()),   // 仅记录连接状态和失败步骤。
	}, nil
}

// normalizeConfig 检查地址、认证及超时；错误信息不拼接Broker原文或密码。
func normalizeConfig(config *Config) error {
	if err := validateBroker(config.Broker); err != nil {
		return err
	}
	if !operatorPattern.MatchString(config.ClientID) || config.Username == "" || config.Password == "" {
		return errors.New("会员MQTT须配置有效ClientID前缀及服务账号密码")
	}
	if config.MaxRetries < 0 || config.MaxRetries > 100 {
		return errors.New("会员MQTT最大重试次数须为0～100")
	}
	for _, option := range []struct {
		value    *int64
		fallback int64
		maximum  int64
	}{
		{
			value:    &config.ConnectTimeout, // 单次连接等待毫秒数。
			fallback: 3000,                   // 未配置时最多等待3秒。
			maximum:  30000,                  // 不允许超出30秒。
		},
		{
			value:    &config.PublishTimeout, // 单次Broker发布确认等待毫秒数。
			fallback: 3000,                   // 未配置时最多等待3秒。
			maximum:  30000,                  // 不允许超出30秒。
		},
		{
			value:    &config.RetryInterval, // 连接失败后重试间隔毫秒数。
			fallback: 5000,                  // 未配置时每5秒重试。
			maximum:  60000,                 // 间隔不允许超出1分钟。
		},
	} {
		if *option.value == 0 {
			*option.value = option.fallback // 0使用默认值；负数不隐式关闭超时。
		}
		if *option.value < 100 || *option.value > option.maximum {
			return errors.New("会员MQTT超时或重连间隔超出允许的毫秒范围")
		}
	}
	return nil
}

// validateBroker 拒绝含凭据或查询参数的地址；TLS和WSS沿用系统证书验证，不跳过校验。
func validateBroker(address string) error {
	broker, err := url.Parse(address)
	if err != nil || broker.Hostname() == "" || broker.Port() == "" || broker.User != nil ||
		broker.RawQuery != "" || broker.Fragment != "" {
		return errors.New("会员MQTT地址须含协议、主机及端口，不能包含凭据或查询参数")
	}
	port, err := strconv.Atoi(broker.Port())
	if err != nil || port < 1 || port > 65535 {
		return errors.New("会员MQTT端口须为1～65535")
	}
	switch broker.Scheme {
	case "tcp", "ssl", "tls":
		if broker.Path != "" {
			return errors.New("会员MQTT的TCP或TLS入口不能包含路径")
		}
	case "ws", "wss":
	default:
		return errors.New("会员MQTT仅支持tcp、ssl、tls、ws或wss连接")
	}
	return nil
}

// Run 按配置限制重连次数；连接成功后清零，耗尽后重启服务恢复，不写库或阻塞RPC监听。
func (c *Client) Run(ctx context.Context) {
	if c == nil || !c.running.CompareAndSwap(false, true) {
		return
	}
	retries := 0 // 不含首次连接；成功连接后重新计算连续重试次数。
	for ctx.Err() == nil {
		if c.connect(ctx) { // 每次新建连接；认证成功后才清零。
			retries = 0
		}
		if ctx.Err() != nil {
			return
		}
		if retries >= c.config.MaxRetries {
			c.logger.Error("会员MQTT重连次数已耗尽，停止重连；RPC继续运行，重启服务后再试")
			return
		}
		retries++ // 记录即将执行的重试，取消等待后不再连接。
		c.logger.Infow("会员MQTT连接不可用，等待重试", logx.Field("retry", retries),
			logx.Field("maxRetries", c.config.MaxRetries))
		timer := time.NewTimer(time.Duration(c.config.RetryInterval) * time.Millisecond) // 毫秒转重试等待时间。
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// connect 单次连接最多等待配置超时；返回是否曾认证成功，供Run清零重试计数。
func (c *Client) connect(ctx context.Context) bool {
	lost := make(chan struct{}, 1)
	options := c.options() // 构造选项不产生网络请求，下一步Connect才实际连接Broker。
	options.SetConnectionLostHandler(func(_ mqtt.Client, _ error) {
		select {
		case lost <- struct{}{}:
		default:
		}
	})
	client := mqtt.NewClient(options)
	defer client.Disconnect(250) // 退出或失败均释放本次连接，最多等待250毫秒处理断开。
	// 连接认证最多等待 ConnectTimeout 毫秒，失败交给 Run 计次重试。
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(c.config.ConnectTimeout)*time.Millisecond)
	defer cancel()
	if err := waitToken(callCtx, client.Connect()); err != nil {
		if ctx.Err() == nil {
			c.logger.Error("会员MQTT连接失败，请核对Broker及服务认证；原服务可继续运行")
		}
		return false
	}
	c.mu.Lock()
	c.current = client // 仅开放已经通过MQTT认证的连接，断线期间不向库内存队列塞入消息。
	c.mu.Unlock()
	select {
	case c.changes <- struct{}{}:
	default:
	} // 只提示发送后台检查，既有重试次数及重试期限不变。
	defer func() {
		c.mu.Lock()
		c.current = nil
		c.mu.Unlock()
	}()
	c.logger.Info("会员MQTT已连接Broker；是否发布提醒由发送后台控制")
	select {
	case <-ctx.Done():
	case <-lost:
	}
	return true // 成功连接后的断线开启新一轮有限重试。
}

// options 沿用旧版Paho客户端与60秒保活，改为统一后台重连、有限等待及临时会话。
func (c *Client) options() *mqtt.ClientOptions {
	options := mqtt.NewClientOptions()     // 只构造连接配置，此处不连接Broker或发送提醒。
	options.AddBroker(c.config.Broker)     // 消息RPC连接的Broker入口，地址取自MemberMQTT配置。
	options.SetClientID(c.id)              // 使用已追加随机ID的实例标识，避免不同进程互相踢下线。
	options.SetUsername(c.config.Username) // Broker校验的后端发布账号，不是会员登录账号。
	options.SetPassword(c.config.Password) // 与Broker认证配置配对的发布密码，不写入日志。

	options.SetProtocolVersion(4)            // MQTT 3.1.1，不进行版本回退造成额外连接等待。
	options.SetCleanSession(true)            // 不把提醒当离线收件箱，完整消息后续仍从HTTP查询。
	options.SetAutoReconnect(false)          // Run统一管理断线及首次失败，避免两套重连循环竞争。
	options.SetConnectRetry(false)           // 连接失败交Run定时重试，发布调用不主动重连。
	options.SetKeepAlive(60 * time.Second)   // 保活间隔60秒，空闲时通过心跳检查连接。
	options.SetPingTimeout(10 * time.Second) // 心跳响应最多等待10秒，超时判定连接丢失。

	options.SetConnectTimeout(time.Duration(c.config.ConnectTimeout) * time.Millisecond) // 毫秒转为单次连接超时。
	options.SetWriteTimeout(time.Duration(c.config.PublishTimeout) * time.Millisecond)   // 毫秒转为单次报文写入超时。

	return options // 交给connect创建客户端，再由Connect实际建立连接。
}

// Connected 只表示当前MQTT连接已建立，不表示会员在线、已收到提醒或已阅读。
func (c *Client) Connected() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.current != nil && c.current.IsConnectionOpen()
}

// Publish 向本站指定会员发送QoS1非保留提醒；Broker确认不等于会员收件或已读，不改变数据库状态。
func (c *Client) Publish(ctx context.Context, operatorCode string, memberID, noticeID int64) error {
	if c == nil {
		return errors.New("会员MQTT未启用")
	}
	if !operatorPattern.MatchString(operatorCode) || memberID <= 0 || noticeID <= 0 {
		return errors.New("会员MQTT提醒须提供有效分站编码、会员ID和通知ID")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.RLock()
	client := c.current
	c.mu.RUnlock()
	if client == nil || !client.IsConnectionOpen() {
		return ErrNotConnected
	}
	data, err := json.Marshal(reminder{
		Type:         "member_notice_created", // 提醒类型，前端后续据此重新查列表及未读数。
		OperatorCode: operatorCode,            // 必须由已认证业务提供，不能取未经校验的HTTP参数。
		MemberID:     memberID,                // 与主题中的接收会员保持一致。
		NoticeID:     noticeID,                // 前端按此ID去重，QoS1可能重复投递。
	})
	if err != nil {
		return err
	}
	topic := fmt.Sprintf("notice/partner/%s/member/%d", operatorCode, memberID) // 按分站与会员隔离主题。
	// 按 PublishTimeout 毫秒限制等待确认的时间，超时后无法确定 Broker 是否已接收。
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(c.config.PublishTimeout)*time.Millisecond)
	defer cancel()
	if err = waitToken(callCtx, client.Publish(topic, 1, false, data)); err != nil {
		// 发出后超时或取消时结果未知，调用方不能宣称未发送；本组件不自动重试或写收件状态。
		return fmt.Errorf("会员MQTT未确认发布结果，可能已到达Broker: %w", err)
	}
	return nil // 仅说明收到Broker的QoS1确认，不能标记会员已读。
}

// waitToken 按调用上下文等待连接或发布确认，不无限阻塞；避免把网络错误原文中的地址返回前端。
func waitToken(ctx context.Context, token mqtt.Token) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-token.Done():
		if err := token.Error(); err != nil {
			return errors.New("MQTT连接或协议确认失败")
		}
		return nil
	}
}

// Changes 发送后台等待本实例Broker连接就绪；nil客户端不产生信号。
func (c *Client) Changes() <-chan struct{} {
	if c == nil {
		return nil
	}
	return c.changes
}
