package membermqtt

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const sessionPrefix = "member-session_"

var operatorPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// Identity 由统一会员认证入口提供，不能从HTTP请求参数直接构造。
type Identity struct {
	OperatorCode string   // 登录所属分站编码。
	MemberID     int64    // 登录会员ID，正整数。
	ExpiresAt    int64    // 登录到期Unix秒，凭据不延长登录。
	SessionHash  [32]byte // 登录Token的SHA-256摘要，用于凭据复用和通知会话撤销。
}

// Credential 是下发会员端的只读连接资料，管理账号始终留在API配置内。
type Credential struct {
	Broker    string // 浏览器WS/WSS入口。
	Username  string // 订阅身份，签名模式与本次连接编号绑定。
	Password  string // 签名模式为绑定连接的 HMAC，旧模式为随机密码。
	ClientID  string // 本次连接独立ID，同一登录的多个页面不共用连接ID。
	Topic     string // 当前分站、当前会员的精确主题。
	ExpiresAt int64  // 到期 Unix 秒，签名模式由插件断开，旧模式由 API 定期清理。
}

// Issue 签名模式直接签发独立凭据；旧模式复用未临近到期的账号或等待Broker确认创建。
func (m *Manager) Issue(ctx context.Context, identity Identity, store *redis.Client) (*Credential, error) {
	if m == nil {
		return nil, status.Error(codes.Unavailable, "会员MQTT凭据服务未启用")
	}
	if m.config.Signed {
		return m.issueTicket(ctx, identity, store) // 无须排队建号，复用当前登录撤销标记。
	}
	if !m.acquire(ctx) {
		return nil, status.Error(codes.Unavailable, "会员MQTT凭据服务繁忙")
	}
	defer m.release()
	if !m.available() {
		return nil, status.Error(codes.Unavailable, "会员Broker暂不可用")
	}
	now := time.Now().Unix() // 排队结束后取Unix秒，避免等待期间登录到期仍沿用旧时间。
	if err := validateCredentialIdentity(identity, now); err != nil {
		return nil, err
	}
	if err := CheckSession(ctx, store, identity.SessionHash); err != nil {
		return nil, err
	}
	m.pruneCache(now) // 只清理内存过期项，Broker账号由后台独立撤销。
	if value, ok := m.sessions[identity.SessionHash]; ok && reusable(value, identity, now) {
		if err := registerSession(ctx, store, identity, value.Username); err != nil {
			return nil, err
		}
		value.ClientID = "member-" + uuid.NewString() // 账号复用，连接标识每次独立，多个页面不互踢。
		return &value, nil                            // 返回副本，调用方不能修改缓存中的凭据。
	}
	if len(m.sessions) >= 1024 {
		return nil, status.Error(codes.Unavailable, "会员MQTT凭据申请过多，请稍后重试")
	}
	value, err := m.createCredential(ctx, identity, now, store)
	if err != nil {
		if status.Code(err) != codes.Unknown {
			return nil, err // Redis撤销和登记失败保留认证或不可用语义，不误报Broker创建失败。
		}
		m.setReady(false) // 下次清理确认成功后才恢复，部分登记按带期限名称清理，不返回不确定凭据。
		m.logger.Error("会员MQTT账号登记未获完整确认，暂停发放并等待后台核对；不记录登录或订阅密码")
		return nil, status.Error(codes.Unavailable, "会员MQTT凭据登记暂不可用")
	}
	if value.ExpiresAt <= time.Now().Unix() {
		return nil, status.Error(codes.Unauthenticated, "会员登录已过期")
	}
	// 并发退出可能发生在登记过程中；再次检查后才下发，失败时尽力撤销未返回的账号。
	if err := CheckSession(ctx, store, identity.SessionHash); err != nil {
		if removeErr := m.removeCredential(ctx, value.Username); removeErr != nil {
			m.logger.Error("会员凭据下发前撤销失败，未下发密码；退出请求可重试，到期扫描继续清理")
		}
		return nil, err
	}
	m.sessions[identity.SessionHash] = *value // 原Token不保存，短期密码只在内存中缓存。
	return value, nil
}

// validateCredentialIdentity 申请凭据前核对分站主题范围、会员ID和登录期限，不访问Redis或Broker。
func validateCredentialIdentity(identity Identity, now int64) error {
	if !operatorPattern.MatchString(identity.OperatorCode) || identity.MemberID <= 0 {
		return status.Error(codes.Unauthenticated, "会员登录身份无效")
	}
	if identity.ExpiresAt <= now {
		return status.Error(codes.Unauthenticated, "会员登录已过期")
	}
	return nil
}

// available 不把收到管理连接确认等同于完成默认权限核对。
func (m *Manager) available() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ready && m.client != nil && m.client.IsConnectionOpen()
}

// reusable 同一登录复用凭据，临近MQTT期限时可重新领取；登录即将到期不反复创建账号。
func reusable(value Credential, identity Identity, now int64) bool {
	topic := fmt.Sprintf("notice/partner/%s/member/%d", identity.OperatorCode, identity.MemberID)
	if value.Topic != topic || value.ExpiresAt > identity.ExpiresAt || value.ExpiresAt <= now {
		return false
	}
	return value.ExpiresAt > now+5 || value.ExpiresAt == identity.ExpiresAt
}

// pruneCache 不影响已登记Broker账号，也不修改通知与个人状态。
func (m *Manager) pruneCache(now int64) {
	for key, value := range m.sessions {
		if value.ExpiresAt <= now {
			delete(m.sessions, key)
		}
	}
}

// createCredential 先建精确只读角色，再把新账号绑定该角色，不授予发布或管理权限。
func (m *Manager) createCredential(ctx context.Context, identity Identity, now int64, store *redis.Client) (*Credential, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, errControl
	}
	expiresAt := identity.ExpiresAt // 默认与当前Token同一Unix秒到期，不延长会员登录。
	if m.config.CredentialTTL > 0 {
		expiresAt = min(now+m.config.CredentialTTL, expiresAt) // 显式短期限仍不能晚于登录到期。
	}
	name := fmt.Sprintf("%s%d_%s", sessionPrefix, expiresAt, uuid.NewString())                    // 重启后仍能识别到期账号及孤立角色。
	topic := fmt.Sprintf("notice/partner/%s/member/%d", identity.OperatorCode, identity.MemberID) // 与提醒发布端一致。
	value := &Credential{
		Broker:    m.config.WebBroker,                           // 只返回浏览器入口。
		Username:  name,                                         // 随机一次性订阅账号。
		Password:  base64.RawURLEncoding.EncodeToString(secret), // 不复用或暴露登录Token。
		ClientID:  "member-" + uuid.NewString(),                 // 本次连接独立标识。
		Topic:     topic,                                        // 当前分站及会员的精确主题。
		ExpiresAt: expiresAt,                                    // 由定时清理撤销，管理故障时恢复后处理。
	}
	// 先原子检查退出标记并登记账号名称；API重启、换实例或领取多批凭据后仍可找回全部账号。
	if err := registerSession(ctx, store, identity, name); err != nil {
		return nil, err
	}
	if _, err := m.execute(ctx, roleCommand(value)); err != nil {
		return nil, err
	}
	_, err := m.execute(ctx, map[string]any{
		"command":  "createClient", // 插件持久化新账号，不写业务数据库。
		"username": value.Username, // 绑定带期限随机账号。
		"password": value.Password, // 仅通过已认证管理连接发送，不记录命令正文。
		"roles": []map[string]any{
			{"rolename": value.Username}, // 仅使用本次创建的精确只读角色。
		},
	})
	if err != nil {
		return nil, err // 结果未知时不下发；部分账号及角色在到期扫描时清理。
	}
	return value, nil
}

// roleCommand 只允许精确订阅及接收同一主题；不含publishClientSend及通配订阅授权。
func roleCommand(value *Credential) map[string]any {
	return map[string]any{
		"command":  "createRole", // 单个会员会话独立角色，不能使用共享会员角色。
		"rolename": value.Username,
		"acls": []map[string]any{
			{
				"acltype": "subscribeLiteral", // 要求订阅字符串与精确主题一致，不能替换为#或+。
				"topic":   value.Topic,        // 身份来自统一认证结果。
				"allow":   true,               // 仅允许这条订阅。
			},
			{
				"acltype": "publishClientReceive", // 仅能接收本会员主题上的提醒。
				"topic":   value.Topic,
				"allow":   true,
			},
		},
	}
}

// checkDefaults 要求发送、接收及订阅默认拒绝，防止本角色未列出的动作从全局得到允许。
func (m *Manager) checkDefaults(ctx context.Context) error {
	data, err := m.execute(ctx, map[string]any{"command": "getDefaultACLAccess"})
	if err != nil {
		return err
	}
	var result struct {
		ACLs []struct {
			Type  string `json:"acltype"`
			Allow bool   `json:"allow"`
		} `json:"acls"`
	}
	if json.Unmarshal(data, &result) != nil {
		return errControl
	}
	denied := make(map[string]bool)
	for _, acl := range result.ACLs {
		denied[acl.Type] = !acl.Allow
	}
	if !denied["publishClientSend"] || !denied["publishClientReceive"] || !denied["subscribe"] {
		return errControl
	}
	return nil
}

// cleanup 先完整分页列出账号和角色，再删除到期项，避免边分页边删除造成偏移遗漏。
// 删除账号会由Mosquitto断开对应连接；API停机或管理故障期间不保证硬到期，恢复后先补清再发放。
func (m *Manager) cleanup(ctx context.Context) error {
	now := time.Now().Unix() // 当前Unix秒供扫描与缓存过期比较。
	m.pruneCache(now)
	for _, kind := range []string{"Clients", "Roles"} {
		names, err := m.expiredNames(ctx, kind, now) // 只扫描，不在分页过程中删除。
		if err != nil {
			return err
		}
		for _, name := range names {
			if err := m.remove(ctx, kind, name); err != nil {
				return err
			}
		}
	}
	return nil
}

// expiredNames 每页最多100项，最多100页；数量或回复异常则暂停发放，不无限占用后台。
func (m *Manager) expiredNames(ctx context.Context, kind string, now int64) ([]string, error) {
	var expired []string
	for offset := 0; offset < 10000; offset += 100 {
		data, err := m.execute(ctx, map[string]any{
			"command": "list" + kind, // 固定为账号或角色列表，不接受外部指定命令。
			"count":   100,           // 控制单条回复大小。
			"offset":  offset,        // 删除前只做只读分页。
			"verbose": false,         // 仅名称，不读取密码哈希。
		})
		if err != nil {
			return nil, err
		}
		names, total, err := decodeNames(data, kind)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if sessionExpired(name, now) {
				expired = append(expired, name)
			}
		}
		if offset+len(names) >= total {
			return expired, nil
		}
		if len(names) == 0 {
			return nil, errControl // 拒绝异常分页，避免将未清理完成描述为就绪。
		}
	}
	return nil, errControl
}

// decodeNames 只解析管理列表的名称与总数，不把底层报文或密码写入日志。
func decodeNames(data json.RawMessage, kind string) ([]string, int, error) {
	var result struct {
		Clients []string `json:"clients"`
		Roles   []string `json:"roles"`
		Total   *int     `json:"totalCount"`
	}
	if json.Unmarshal(data, &result) != nil || result.Total == nil || *result.Total < 0 {
		return nil, 0, errControl
	}
	names := result.Clients
	if kind == "Roles" {
		names = result.Roles
	}
	if len(names) > 100 || len(names) > *result.Total {
		return nil, 0, errControl
	}
	return names, *result.Total, nil
}

// sessionExpired 仅识别本功能的完整名称，不能删除发布账号、测试账号或其他业务角色。
func sessionExpired(name string, now int64) bool {
	if !strings.HasPrefix(name, sessionPrefix) {
		return false
	}
	parts := strings.SplitN(strings.TrimPrefix(name, sessionPrefix), "_", 2)
	if len(parts) != 2 {
		return false
	}
	expiresAt, err := strconv.ParseInt(parts[0], 10, 64)
	id, idErr := uuid.Parse(parts[1])
	return err == nil && idErr == nil && id.String() == parts[1] && expiresAt > 0 && expiresAt <= now
}

// remove 账号先删除并踢断连接，再清理孤立角色；并发实例已删同名对象视为完成。
func (m *Manager) remove(ctx context.Context, kind, name string) error {
	command := "deleteClient"
	field := "username"
	if kind == "Roles" {
		command = "deleteRole"
		field = "rolename"
	}
	_, err := m.execute(ctx, map[string]any{
		"command": command, // 控制命令确认才表示插件已处理，不把PUBACK当作删除成功。
		field:     name,    // 仅限本功能的到期对象或当前登录会话登记的账号。
	})
	return err
}

// CheckSession 所有会员通知入口查询同一Redis撤销标记；Redis故障返回503，不放行已退出的旧Token。
func CheckSession(ctx context.Context, store *redis.Client, sessionHash [32]byte) error {
	if store == nil {
		return status.Error(codes.Unavailable, "会员通知会话Redis未配置")
	}
	callCtx, cancel := context.WithTimeout(ctx, time.Second) // 单次撤销查询最多1秒，不影响HTTP监听。
	defer cancel()
	revoked, err := store.Exists(callCtx, sessionKeys(sessionHash)[0]).Result()
	if err != nil {
		return status.Error(codes.Unavailable, "会员通知会话暂不可用")
	}
	if revoked != 0 {
		return status.Error(codes.Unauthenticated, "会员通知会话已退出，请重新登录")
	}
	return nil
}

// sessionKeys 同一Token的标记和账号集合使用同一Redis槽，只保存SHA-256摘要，不保存登录或MQTT密码。
func sessionKeys(sessionHash [32]byte) []string {
	prefix := "operator-message:member-session:{" + hex.EncodeToString(sessionHash[:]) + "}"
	return []string{prefix + ":revoked", prefix + ":mqtt"}
}

// registerSession 原子检查撤销状态并记住待建账号；先登记再创建，防止退出漏掉并发申请。
func registerSession(ctx context.Context, store *redis.Client, identity Identity, name string) error {
	if store == nil {
		return status.Error(codes.Unavailable, "会员通知会话Redis未配置")
	}
	callCtx, cancel := context.WithTimeout(ctx, time.Second) // Redis登记最多1秒，不在此创建Broker账号。
	defer cancel()
	result, err := store.Eval(callCtx, `
if redis.call('EXISTS', KEYS[1]) == 1 then return 0 end
if redis.call('SCARD', KEYS[2]) >= 1024 and redis.call('SISMEMBER', KEYS[2], ARGV[1]) == 0 then return -1 end
redis.call('SADD', KEYS[2], ARGV[1])
redis.call('EXPIREAT', KEYS[2], ARGV[2])
return 1`, sessionKeys(identity.SessionHash), name, identity.ExpiresAt+60).Int()
	if err != nil || result == -1 {
		return status.Error(codes.Unavailable, "会员通知会话登记暂不可用")
	}
	if result != 1 {
		return status.Error(codes.Unauthenticated, "会员通知会话已退出，请重新登录")
	}
	return nil
}

// Revoke 先持久化退出标记，再通知插件断开连接或清理旧账号；失败返回503，重复调用继续清理。
// 同一Token的多个页面一起断开，不影响其他Token；不删除通知或修改个人已读状态。
func (m *Manager) Revoke(ctx context.Context, identity Identity, store *redis.Client) error {
	names, err := revokeSession(ctx, store, identity) // Redis原子封禁新申请并读取历次登记，标记保留至登录到期后60秒。
	if err != nil {
		return err
	}
	if m == nil {
		if len(names) == 0 {
			return nil
		}
		return status.Error(codes.Unavailable, "会员Broker暂不可用，退出清理请重试")
	}
	if !m.acquire(ctx) {
		return status.Error(codes.Unavailable, "会员MQTT退出清理繁忙，请重试")
	}
	defer m.release()
	if m.config.Signed {
		return m.revokeTicket(ctx, identity) // Redis已禁止重领，插件确认后才向前端报告成功。
	}
	if value, ok := m.sessions[identity.SessionHash]; ok {
		names = append(names, value.Username) // 兼容本进程在新增退出登记前缓存的凭据，其他旧账号仍由原到期扫描处理。
	}
	delete(m.sessions, identity.SessionHash) // 只移除本次Token缓存，Redis标记保留，不能重新领取。
	for _, name := range names {
		if !sessionExpired(name, identity.ExpiresAt) || !m.available() {
			return status.Error(codes.Unavailable, "会员MQTT退出清理暂不可用，请重试")
		}
		if err := m.removeCredential(ctx, name); err != nil {
			m.logger.Error("会员MQTT退出删除未获确认，保留Redis撤销标记与账号清单供重试；不记录凭据")
			return status.Error(codes.Unavailable, "会员MQTT退出清理暂不可用，请重试")
		}
	}
	return nil
}

// revokeSession 在同一原子操作内封禁Token并读取账号清单；仅写Redis，清单保留供跨实例重试。
func revokeSession(ctx context.Context, store *redis.Client, identity Identity) ([]string, error) {
	if store == nil {
		return nil, status.Error(codes.Unavailable, "会员通知会话Redis未配置")
	}
	callCtx, cancel := context.WithTimeout(ctx, time.Second) // 最多1秒完成标记；失败不能宣称退出成功。
	defer cancel()
	// 退出标记保留到登录到期后 60 秒。旧模式同时取回动态账号，签名模式无需登记账号。
	names, err := store.Eval(callCtx, `
redis.call('SET', KEYS[1], '1')
redis.call('EXPIREAT', KEYS[1], ARGV[1])
return redis.call('SMEMBERS', KEYS[2])`, sessionKeys(identity.SessionHash), identity.ExpiresAt+60).StringSlice()
	if err != nil {
		return nil, status.Error(codes.Unavailable, "会员通知退出暂不可用，请重试")
	}
	return names, nil
}

// removeCredential 只有插件确认删除账号后才清理角色；账号删除会断开它的全部在线连接。
func (m *Manager) removeCredential(ctx context.Context, name string) error {
	if err := m.remove(ctx, "Clients", name); err != nil {
		return err
	}
	return m.remove(ctx, "Roles", name)
}
