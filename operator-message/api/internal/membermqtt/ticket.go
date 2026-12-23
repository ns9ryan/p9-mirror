package membermqtt

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// commandTopic 新旧插件的请求和应答分开，管理账号沿用原认证。
func (manager *Manager) commandTopic() string {
	if manager.config.Signed {
		return "$CONTROL/member-ticket/v1"
	}
	return controlTopic
}

// sign 用 HMAC-SHA256 生成小写十六进制签名，调用方用不同前缀区分握手、会话和凭据。
func (manager *Manager) sign(input string) string {
	mac := hmac.New(sha256.New, []byte(manager.config.SigningKey))
	mac.Write([]byte(input))
	return hex.EncodeToString(mac.Sum(nil))
}

// checkPlugin 校验本次启动标识和密钥是否配对，失败不回退到其他认证模式。
func (manager *Manager) checkPlugin(ctx context.Context) error {
	// 已订阅管理回复，发送 hello 并等待插件回执。
	data, err := manager.execute(ctx, map[string]any{
		"command": "hello", // 每次建立管理连接时核对一次。
	})
	var reply struct {
		Epoch string `json:"epoch"` // 插件本次启动的随机标识。
		Proof string `json:"proof"` // 插件用配对密钥对启动标识计算的签名。
	}
	if err != nil || json.Unmarshal(data, &reply) != nil || len(reply.Epoch) != 32 {
		return errControl
	}
	// 本地计算期望值并按固定时间比较，验证通过后才允许签发。
	expected := manager.sign("hello:" + reply.Epoch)
	if !hmac.Equal([]byte(expected), []byte(reply.Proof)) {
		return errControl
	}
	manager.mu.Lock()
	manager.epoch = reply.Epoch
	manager.ready = true
	manager.mu.Unlock()
	return nil
}

// issueTicket 每次领取独立ClientID，绑定个人主题和登录会话；不创建账号、角色或常驻缓存。
func (manager *Manager) issueTicket(ctx context.Context, identity Identity, store *redis.Client) (*Credential, error) {
	// 在同一把锁下读取连接状态及启动标识，查询 Redis 前释放锁。
	manager.mu.Lock()
	epoch := manager.epoch
	ready := manager.ready && manager.client != nil && manager.client.IsConnectionOpen()
	manager.mu.Unlock()
	if !ready || epoch == "" {
		return nil, status.Error(codes.Unavailable, "会员Broker暂不可用")
	}
	// 签发前复查 Redis 的退出标记，查询失败或登录已撤销时停止发放。
	if err := CheckSession(ctx, store, identity.SessionHash); err != nil {
		return nil, err
	}
	now := time.Now().Unix() // 认证完成后的Unix秒，凭据不得延长登录期限。
	if err := validateCredentialIdentity(identity, now); err != nil {
		return nil, err
	}
	return manager.ticket(identity, epoch, now), nil
}

// ticket 签名覆盖Broker启动标识、站点、会员、登录、到期秒和独立连接ID。
func (manager *Manager) ticket(identity Identity, epoch string, now int64) *Credential {
	expiry := min(identity.ExpiresAt, now+manager.config.CredentialTTL) // 取登录截止和凭据期限中较早的 Unix 秒。
	// 同一登录的多个页面共用撤销标识，Broker 无需持有原登录令牌。
	session := manager.sign("session:" + hex.EncodeToString(identity.SessionHash[:]))
	name := fmt.Sprintf("mt1:%s:%d:%d:%s", identity.OperatorCode, identity.MemberID, expiry, session) // 与插件解析顺序一致。
	clientID := "member-" + uuid.NewString()                                                          // 不同页面独立连接。
	return &Credential{
		Broker:    manager.config.WebBroker,                                                             // 浏览器订阅入口。
		Username:  name,                                                                                 // 仅包含签名所需的身份字段。
		Password:  manager.sign("ticket:" + epoch + ":" + name + ":" + clientID),                        // 绑定连接的短期签名。
		ClientID:  clientID,                                                                             // 必须原样用于本次连接。
		Topic:     fmt.Sprintf("notice/partner/%s/member/%d", identity.OperatorCode, identity.MemberID), // 个人主题。
		ExpiresAt: expiry,                                                                               // Unix秒，前端到期前重新领取并连接。
	}
}

// revokeTicket 同一登录的所有页面共用会话标识，重试不延长任何凭据期限。
func (manager *Manager) revokeTicket(ctx context.Context, identity Identity) error {
	if manager.available() {
		// 复用管理连接发送撤销指令，收到插件业务回复后才确认退出。
		_, err := manager.execute(ctx, map[string]any{
			"command": "revoke",                                                               // 断开同一登录下的所有页面。
			"session": manager.sign("session:" + hex.EncodeToString(identity.SessionHash[:])), // 与签发时使用同一撤销标识。
		})
		if err == nil {
			return nil
		}
	}
	// 管理连接不可用或未收到确认时，保留 Redis 退出标记，允许重复调用。
	return status.Error(codes.Unavailable, "会员MQTT退出未确认，请重试")
}
