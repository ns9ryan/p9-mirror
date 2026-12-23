// Package membermqtt 为会员签发精确主题的只读凭据，兼容旧动态账号模式。
package membermqtt

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

const controlTopic = "$CONTROL/dynamic-security/v1"

// Config 管理入口仅供API使用，WebBroker才会返回会员端；New不进行网络连接。
type Config struct {
	Signed          bool   `json:",optional"`      // 启用签名凭据，关闭时沿用动态账号。
	SigningKey      string `json:",optional"`      // 与专用Broker配对的32字节十六进制密钥。
	Enabled         bool   `json:",optional"`      // false关闭凭据接口及管理后台。
	Broker          string `json:",optional"`      // API连接Mosquitto的TCP/TLS或WS/WSS入口。
	WebBroker       string `json:",optional"`      // 浏览器实际可达的WS/WSS地址。
	Username        string `json:",optional"`      // API 的管理账号，签名模式只允许握手和撤销。
	Password        string `json:",optional"`      // 与Broker动态安全配置中的管理账号哈希配对。
	CredentialTTL   int64  `json:",optional"`      // 有效期 30～3600 秒，不晚于登录到期。仅旧模式允许 0 跟随登录。
	CommandTimeout  int64  `json:",default=3000"`  // 单次连接或控制命令等待毫秒数，500～10000。
	RetryInterval   int64  `json:",default=5000"`  // 首次失败及断线后等待毫秒数，1000～60000。
	MaxRetries      int    `json:",default=5"`     // 首次之外最多重试次数，0～100；0不重试，连接就绪后清零。
	CleanupInterval int64  `json:",default=10000"` // 旧模式清理到期账号的间隔，1000～60000 毫秒。
}

// Manager 串行发送 Broker 管理命令，签名凭据在本地生成，无需排队创建账号。
type Manager struct {
	config   Config
	logger   logx.Logger
	gate     chan struct{} // 串行处理插件握手、退出或旧版账号管理。
	mu       sync.Mutex    // 保护连接、就绪状态及当前响应等待者。
	client   mqtt.Client
	ready    bool
	epoch    string                  // 插件启动随机标识，重启后旧凭据自动失效。
	pending  *pendingCommand         // 当前等待插件确认的命令，超时或完成后清空。
	sessions map[[32]byte]Credential // 仅旧模式缓存登录摘要对应的凭据，最多 1024 条。
}

type pendingCommand struct {
	id      string            // 匹配本实例发出的单次命令。
	command string            // 应答中的操作名须与请求一致。
	result  chan commandReply // 接收一次匹配的插件回复。
}

type commandReply struct {
	Command string          `json:"command"`         // 插件已处理的操作名。
	ID      string          `json:"correlationData"` // 原命令关联编号。
	Error   string          `json:"error"`           // 非空表示插件报告错误，不向会员透传。
	Data    json.RawMessage `json:"data"`            // 签名握手证明或旧版账号管理结果。
}

var errControl = errors.New("会员Broker管理连接或命令未获确认")

// New 仅检查配置；无效配置由调用方记录并停用此功能，不改变HTTP监听。
func New(config Config) (*Manager, error) {
	if !config.Enabled {
		return nil, nil
	}
	if err := validateConfig(config); err != nil {
		return nil, err
	}
	return &Manager{
		config:   config,                                 // 保存管理端和订阅端各自入口。
		logger:   logx.WithContext(context.Background()), // 后台独立日志，不记录命令正文和密码。
		gate:     make(chan struct{}, 1),                 // 超时请求可取消排队，不无限阻塞。
		sessions: make(map[[32]byte]Credential),          // 原始登录Token不进入缓存。
	}, nil
}

// validateConfig 拒绝含内嵌凭据的URL和无界等待参数，内部联调可用WS，正式页面须部署WSS。
func validateConfig(config Config) error {
	if config.Signed {
		if err := validateSigning(config); err != nil {
			return err
		}
	}
	if config.Username == "" || config.Password == "" || strings.TrimSpace(config.Username) != config.Username {
		return errors.New("会员Broker管理账号密码不能为空")
	}
	if err := validateURL(config.Broker, false); err != nil {
		return err
	}
	if err := validateURL(config.WebBroker, true); err != nil {
		return err
	}
	return validateTiming(config)
}

// validateSigning 签名模式只接受专用插件的管理账号、密钥格式和有限期限。
func validateSigning(config Config) error {
	if len(config.SigningKey) != 64 || strings.Trim(config.SigningKey, "0123456789abcdef") != "" {
		return errors.New("会员签名密钥须为64位小写十六进制")
	}
	if config.Username != "svc-member-control" || config.CredentialTTL == 0 {
		return errors.New("会员签名模式须配置插件管理账号和有限凭据期限")
	}
	return nil
}

// validateTiming 核对凭据期限、连接重试和旧版清理间隔，单位沿用配置。
func validateTiming(config Config) error {
	if config.CredentialTTL != 0 && (config.CredentialTTL < 30 || config.CredentialTTL > 3600) {
		return errors.New("会员MQTT凭据期限须为0或30～3600秒，0跟随登录到期")
	}
	for _, value := range []int64{config.RetryInterval, config.CleanupInterval} {
		if value < 1000 || value > 60000 {
			return errors.New("会员MQTT重连和清理间隔须为1000～60000毫秒")
		}
	}
	if config.CommandTimeout < 500 || config.CommandTimeout > 10000 {
		return errors.New("会员MQTT管理超时须为500～10000毫秒")
	}
	if config.MaxRetries < 0 || config.MaxRetries > 100 {
		return errors.New("会员MQTT最大重试次数须为0～100")
	}
	return nil
}

// validateURL 区分后端管理与浏览器入口；不关闭TLS证书检查。
func validateURL(value string, browser bool) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("会员Broker地址须为不含凭据、查询或片段的完整URL")
	}
	if parsed.Scheme == "ws" || parsed.Scheme == "wss" {
		return nil
	}
	if !browser && (parsed.Scheme == "tcp" || parsed.Scheme == "tls" || parsed.Scheme == "ssl") && parsed.Path == "" {
		return nil
	}
	return errors.New("会员订阅入口须为WS/WSS，管理入口支持TCP/TLS/WS/WSS")
}

// Run 按配置限制重连次数；就绪后清零，耗尽后重启服务恢复，不阻塞API启动。
func (m *Manager) Run(ctx context.Context) {
	if m == nil {
		return
	}
	retries := 0 // 不含首次连接；仅连接完整就绪后清零。
	for ctx.Err() == nil {
		if m.connect(ctx) { // 订阅回复并核对插件，只有旧模式清理到期账号。
			retries = 0
		}
		if ctx.Err() != nil {
			return
		}
		if retries >= m.config.MaxRetries {
			m.logger.Error("会员Broker管理重连次数已耗尽，停止重连和到期清理；HTTP继续运行，重启服务后再试")
			return
		}
		retries++ // 记录即将执行的重试，取消等待后不再连接。
		m.logger.Errorw("会员Broker管理连接不可用，等待重试", logx.Field("retry", retries),
			logx.Field("maxRetries", m.config.MaxRetries))
		timer := time.NewTimer(time.Duration(m.config.RetryInterval) * time.Millisecond) // 毫秒转重试等待时间。
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// connect 建立独立临时会话；返回是否曾完整就绪，供Run决定是否清零重试计数。
func (m *Manager) connect(ctx context.Context) bool {
	lost := make(chan struct{}, 1)
	options := m.options(lost)
	client := mqtt.NewClient(options) // 只构造；Connect才发起网络连接。
	defer client.Disconnect(0)
	callCtx, cancel := context.WithTimeout(ctx, m.timeout()) // 单次连接最多等待管理超时。
	err := waitToken(callCtx, client.Connect())
	cancel()
	if err != nil {
		return false
	}
	callCtx, cancel = context.WithTimeout(ctx, m.timeout()) // 先订阅回复再开放控制命令。
	responseTopic := m.commandTopic() + "/response"         // 先订阅当前模式的回复主题，避免漏收首次命令应答。
	token := client.Subscribe(responseTopic, 1, m.onMessage)
	err = waitToken(callCtx, token)
	cancel()
	granted, valid := token.(*mqtt.SubscribeToken)
	if err != nil || !valid || granted.Result()[responseTopic] == 128 {
		return false
	}
	m.mu.Lock()
	m.client = client
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.ready = false
		m.client = nil
		m.mu.Unlock()
	}()
	if !m.acquire(ctx) {
		return false
	}
	if m.config.Signed {
		// 只核对插件及签名配置，不创建动态账号，也不启动全量清理定时器。
		err = m.checkPlugin(ctx)
		m.release()
		if err != nil {
			m.logger.Error("会员签名插件未确认，暂停签发并按原连接策略重试")
			return false
		}
		// 握手成功后只等待退出或断线，签名凭据到期由 Broker 处理。
		select {
		case <-ctx.Done():
		case <-lost:
		}
		return true
	}
	// 重连后清空缓存，重新领取时确认Broker确实保存了账号，不复用可能已丢失的配置。
	m.sessions = make(map[[32]byte]Credential)
	err = m.checkDefaults(ctx)
	if err == nil {
		err = m.cleanup(ctx)
	}
	m.release()
	if err != nil {
		m.logger.Error("会员Broker默认权限或到期清理核对失败，暂停发放凭据")
		return false
	}
	m.setReady(true)
	m.logger.Info("会员Broker管理已就绪，只发放会员精确主题的只读凭据")
	m.maintain(ctx, lost) // 到期删除会踢断连接；API或管理链路中断时撤销延迟到恢复。
	return true           // 本次已完整就绪；后续断线或清理失败从新一轮重试开始。
}

// options 管理连接使用独立服务账号及随机ClientID，断线重试统一交给Run。
func (m *Manager) options(lost chan<- struct{}) *mqtt.ClientOptions {
	options := mqtt.NewClientOptions()
	options.AddBroker(m.config.Broker) // API到Mosquitto的管理入口，不返回浏览器。
	options.SetUsername(m.config.Username)
	options.SetPassword(m.config.Password)
	options.SetClientID("member-control-" + uuid.NewString()) // 每个实例独立，避免互踢。
	options.SetProtocolVersion(4)
	options.SetCleanSession(true)
	options.SetAutoReconnect(false)
	options.SetConnectRetry(false)
	options.SetConnectTimeout(m.timeout())
	options.SetWriteTimeout(m.timeout())
	options.SetKeepAlive(30 * time.Second) // 每30秒保活，故障不触发业务重试计数。
	options.SetPingTimeout(5 * time.Second)
	options.SetConnectionLostHandler(func(_ mqtt.Client, _ error) {
		m.setReady(false) // 立即停止发放，不记录可能含连接信息的底层错误正文。
		select {
		case lost <- struct{}{}:
		default:
		}
	})
	return options
}

// maintain 仅旧模式定期清理账号，失败后停止发放并重建管理连接，HTTP 继续运行。
func (m *Manager) maintain(ctx context.Context, lost <-chan struct{}) {
	ticker := time.NewTicker(time.Duration(m.config.CleanupInterval) * time.Millisecond) // 撤销扫描间隔，非硬TTL。
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-lost:
			return
		case <-ticker.C:
			if !m.acquire(ctx) {
				return
			}
			err := m.cleanup(ctx) // 不写业务数据库，不改变通知正文或个人已读状态。
			m.release()
			if err != nil {
				return
			}
			m.setReady(true) // 完整清理再次确认成功后，恢复此前因登记不确定而暂停的发放。
		}
	}
}

// setReady 在连接回调与业务请求之间同步发放开关，不改变HTTP监听状态。
func (m *Manager) setReady(value bool) {
	m.mu.Lock()
	m.ready = value
	m.mu.Unlock()
}

// timeout 将配置毫秒转换为每次网络操作的最大等待时间。
func (m *Manager) timeout() time.Duration {
	return time.Duration(m.config.CommandTimeout) * time.Millisecond // 毫秒转单次管理操作期限。
}

// acquire 串行处理管理命令，等待期间可取消，避免多个命令同时占用回复通道。
func (m *Manager) acquire(ctx context.Context) bool {
	select {
	case m.gate <- struct{}{}:
		if ctx.Err() != nil {
			m.release()
			return false
		}
		return true
	case <-ctx.Done():
		return false
	}
}

// release 释放当前管理操作占用的名额。
func (m *Manager) release() {
	<-m.gate
}

// execute 须持有gate；QoS确认之后还要等插件业务回复，超时代表结果未知，不能返回凭据。
func (m *Manager) execute(ctx context.Context, command map[string]any) (json.RawMessage, error) {
	if ctx.Err() != nil {
		return nil, errControl // 已知取消时不再发送下一条控制命令，已在途命令仍按结果未知处理。
	}
	callCtx, cancel := context.WithTimeout(ctx, m.timeout()) // 发布确认和插件回复共用一个总超时。
	defer cancel()
	pending := &pendingCommand{
		id:      uuid.NewString(),            // 单命令关联ID，忽略其他API实例的广播回复。
		command: command["command"].(string), // 仅内部固定命令，不接受HTTP指定操作。
		result:  make(chan commandReply, 1),  // 回调非阻塞交付一次回复。
	}
	command["correlationData"] = pending.id // 回执按编号和命令名匹配，忽略其他实例的回复。
	data, err := json.Marshal(map[string]any{"commands": []any{command}})
	if err != nil {
		return nil, errControl
	}
	m.mu.Lock()
	client := m.client
	m.pending = pending
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.pending = nil
		m.mu.Unlock()
	}()
	if client == nil || !client.IsConnectionOpen() {
		return nil, errControl
	}
	// 先等待 MQTT 发布确认，再从结果通道读取插件的业务处理结果。
	if err = waitToken(callCtx, client.Publish(m.commandTopic(), 1, false, data)); err != nil {
		return nil, errControl
	}
	select {
	case <-callCtx.Done():
		return nil, errControl
	case reply := <-pending.result:
		if missingDeletedObject(reply) {
			return nil, nil // 其他API实例已清理，按幂等成功处理。
		}
		if reply.Error != "" {
			return nil, errControl // 不把插件错误或管理命令中的敏感信息带到HTTP与日志。
		}
		return reply.Data, nil
	}
}

// missingDeletedObject 仅将插件明确的对象不存在视为删除完成，其他管理错误仍停止发放。
func missingDeletedObject(reply commandReply) bool {
	return (reply.Command == "deleteClient" && reply.Error == "Client not found") ||
		(reply.Command == "deleteRole" && reply.Error == "Role not found")
}

// onMessage 只处理当前命令的非保留回复；无关、重复或超长报文不触发账号操作。
func (m *Manager) onMessage(_ mqtt.Client, message mqtt.Message) {
	if message.Retained() || len(message.Payload()) > 65536 {
		return
	}
	var envelope struct {
		Responses []commandReply `json:"responses"`
	}
	if json.Unmarshal(message.Payload(), &envelope) != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, reply := range envelope.Responses {
		if m.pending != nil && reply.ID == m.pending.id && reply.Command == m.pending.command {
			select {
			case m.pending.result <- reply:
			default:
			}
		}
	}
}

// waitToken 按调用期限等待协议确认，不使用无界Wait，不泄露底层连接错误。
func waitToken(ctx context.Context, token mqtt.Token) error {
	select {
	case <-ctx.Done():
		return errControl
	case <-token.Done():
		if token.Error() != nil {
			return errControl
		}
		return nil
	}
}
