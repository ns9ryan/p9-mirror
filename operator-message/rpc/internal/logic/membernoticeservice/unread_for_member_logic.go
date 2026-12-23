package membernoticeservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/rpc/ent/membernoticereceiver"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

// UnreadForMemberLogic 只统计当前会员的有效未读收件，不依赖MQTT提醒结果。
type UnreadForMemberLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewUnreadForMemberLogic 创建会员未读数量逻辑，日志关联当前RPC请求。
func NewUnreadForMemberLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UnreadForMemberLogic {
	return &UnreadForMemberLogic{
		ctx:    ctx,                   // 当前查询请求。
		svcCtx: svcCtx,                // 本服务收件数据库。
		Logger: logx.WithContext(ctx), // 未读查询失败的请求日志。
	}
}

// UnreadForMember 已读、清空、过期及未到发送时间均不计数，查询不写库。
func (l *UnreadForMemberLogic) UnreadForMember(in *membernoticepb.MemberUnreadCountRequest) (*membernoticepb.MemberUnreadCountResponse, error) {
	if err := validateMemberInbox(in.GetIdentity()); err != nil { // 内部范围校验，后续HTTP须接会员认证。
		return nil, err
	}
	now := time.Now().UTC() // 未读数以本次查询时刻判断发送时间和有效期。
	count, err := visibleMemberInbox(l.svcCtx.DB, in.Identity, now).
		Where(membernoticereceiver.ReadAtIsNil()).
		Count(l.ctx)
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	return &membernoticepb.MemberUnreadCountResponse{
		Count: int64(count), // 当前会员可见且尚未阅读的通知数。
	}, nil
}
