package membernoticeservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

// ClearForMemberLogic 清空该会员有效收件，保留共享正文、个人阅读和MQTT状态。
type ClearForMemberLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewClearForMemberLogic 构造当前请求逻辑，不在此处写入删除时间。
func NewClearForMemberLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ClearForMemberLogic {
	return &ClearForMemberLogic{
		ctx:    ctx,                   // 当前内部请求及取消信号。
		svcCtx: svcCtx,                // 本服务接收记录数据库。
		Logger: logx.WithContext(ctx), // 个人清空操作日志。
	}
}

// ClearForMember 原子填入本会员已有有效收件的删除时间，不影响其他会员和后续新通知。
func (l *ClearForMemberLogic) ClearForMember(in *membernoticepb.ClearMemberNoticesRequest) (*membernoticepb.MemberNoticeActionResponse, error) {
	if err := validateMemberInbox(in.GetIdentity()); err != nil { // 核对内部范围，不接受浏览器直接指定身份。
		return nil, err
	}
	count, err := changeMemberInbox(l.ctx, l.svcCtx.DB, in.Identity, true) // 只写空的deleted_at，未读仍保留NULL。
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	return &membernoticepb.MemberNoticeActionResponse{
		Count: count, // 新隐藏的有效收件数，重复清空为0。
	}, nil
}
