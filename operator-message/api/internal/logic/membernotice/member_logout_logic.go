package membernotice

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-message/api/internal/membermqtt"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
)

type MemberLogoutLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewMemberLogoutLogic 创建当前登录通知会话的退出逻辑，不构造新的Redis或Broker连接。
func NewMemberLogoutLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MemberLogoutLogic {
	return &MemberLogoutLogic{
		Logger: logx.WithContext(ctx), // 关联本次退出请求，不记录Token及订阅密码。
		ctx:    ctx,                   // 保留请求取消及超时。
		svcCtx: svcCtx,                // 复用现有Redis及MQTT管理器。
	}
}

// MemberLogout 退出当前Token对应的通知会话，重复调用继续清理；不撤销CRM其他业务或其他登录。
func (l *MemberLogoutLogic) MemberLogout() (*types.MemberLogoutResponse, error) {
	token := ctxdata.RawTokenFromCtx(l.ctx)
	// 退出允许重试已撤销但尚未到期的Token；仍拒绝错误格式、Refresh和过期Token。
	session, err := parseTemporaryMember(token, time.Now().Unix()) // Unix秒检查登录原有到期时间。
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second) // Redis标记、排队和撤销确认合计最多8秒。
	defer cancel()
	identity := membermqtt.Identity{
		OperatorCode: session.identity.OperatorCode, // 当前登录分站，不能由请求指定。
		MemberID:     session.identity.MemberId,     // 当前登录会员，不按会员ID踢掉其他设备。
		ExpiresAt:    session.expiresAt,             // 撤销标记在原登录到期后自动清理。
		SessionHash:  sha256.Sum256([]byte(token)),  // 只用摘要关联账号，不保存原Token。
	}
	// 写入Redis撤销标记并通知插件撤销本次登录，旧模式删除账号和角色。
	if err := l.svcCtx.MemberMQTT.Revoke(ctx, identity, l.svcCtx.Events); err != nil {
		return nil, err
	}
	// 签名模式没有动态账号清单，管理器配置异常时只完成了Redis封禁，不能确认踢线。
	if l.svcCtx.Config.MemberMQTT.Signed && l.svcCtx.MemberMQTT == nil {
		return nil, status.Error(codes.Unavailable, "会员MQTT退出未确认，请重试")
	}
	return &types.MemberLogoutResponse{
		Success: true, // 仅表示通知会话退出，不修改通知正文、已读状态或CRM登录记录。
	}, nil
}
