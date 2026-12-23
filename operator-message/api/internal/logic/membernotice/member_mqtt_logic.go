// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package membernotice

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-message/api/internal/membermqtt"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
)

type MemberMqttLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 内部临时会员Token领取MQTT只读凭据；当前不验证Token签名，不影响登录主流程
func NewMemberMqttLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MemberMqttLogic {
	return &MemberMqttLogic{
		Logger: logx.WithContext(ctx), // 关联本次请求日志，不记录凭据。
		ctx:    ctx,                   // 保留HTTP取消与超时。
		svcCtx: svcCtx,                // 复用API的Broker管理连接。
	}
}

// MemberMqtt 复用收件接口的会员认证结果，领取个人主题凭据，不依赖消息RPC或CRM查询。
func (l *MemberMqttLogic) MemberMqtt() (*types.MemberMQTTResponse, error) {
	session, err := authenticateMember(l.ctx, l.svcCtx) // 共用身份和退出检查，正式认证仍从统一入口替换。
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second) // 签发或旧模式登记合计最多8秒。
	defer cancel()
	sessionHash := sha256.Sum256([]byte(ctxdata.RawTokenFromCtx(l.ctx))) // 用摘要关联登录和退出，不把原令牌交给 Broker。
	// 管理器复查退出标记后签发个人凭据，客户端还需自行连接并订阅。
	value, err := l.svcCtx.MemberMQTT.Issue(ctx, membermqtt.Identity{
		OperatorCode: session.identity.OperatorCode, // 登录所属分站。
		MemberID:     session.identity.MemberId,     // 登录会员，不采用请求参数。
		ExpiresAt:    session.expiresAt,             // 不超过登录期限。
		SessionHash:  sessionHash,                   // 签名模式据此计算跨页面共用的撤销标识。
	}, l.svcCtx.Events)
	if err != nil {
		return nil, err
	}
	return &types.MemberMQTTResponse{
		Broker:    value.Broker,    // 会员浏览器连接Broker的WS/WSS入口。
		Username:  value.Username,  // 当前会话订阅身份，不下发共享服务账号。
		Password:  value.Password,  // 仅本次响应下发，不记录日志。
		ClientID:  value.ClientID,  // 连接时须原样使用。
		Topic:     value.Topic,     // 仅允许读取这一个精确主题。
		ExpiresAt: value.ExpiresAt, // 到期Unix秒，签名模式由Broker按时断开。
		QoS:       1,               // QoS1可能重复，提醒不是个人已读确认。
	}, nil
}
