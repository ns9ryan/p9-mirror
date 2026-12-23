package membernoticeservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/rpc/ent/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernoticereceiver"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

// DetailForMemberLogic 只读查询单条会员收件，不自动写入阅读时间。
type DetailForMemberLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewDetailForMemberLogic 创建会员详情逻辑，日志关联当前RPC请求。
func NewDetailForMemberLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DetailForMemberLogic {
	return &DetailForMemberLogic{
		ctx:    ctx,                   // 当前查询请求。
		svcCtx: svcCtx,                // 本服务通知数据库。
		Logger: logx.WithContext(ctx), // 详情查询失败的请求日志。
	}
}

// DetailForMember 先核对有效收件再读取正文，其他会员、站点及不可见消息统一返回不存在。
func (l *DetailForMemberLogic) DetailForMember(in *membernoticepb.MemberNoticeDetailRequest) (*membernoticepb.MemberNoticeDetailResponse, error) {
	if err := validateMemberInbox(in.GetIdentity()); err != nil { // 内部参数校验，不套用管理员身份。
		return nil, err
	}
	if in.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	now := time.Now().UTC() // 收件和正文查询共用发送及过期判断时间。
	receiver, err := visibleMemberInbox(l.svcCtx.DB, in.Identity, now).
		Where(membernoticereceiver.NoticeIDEQ(in.Id)).
		Only(l.ctx)
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	// 核实收件关系后，按同分站、同通知和有效期读取完整正文，不调用其他服务。
	notice, err := l.svcCtx.DB.MemberNotice.Query().
		Where(membernotice.IDEQ(receiver.NoticeID), membernotice.OperatorCodeEQ(in.Identity.OperatorCode),
			memberNoticeDue(now)).
		Only(l.ctx)
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	item, err := memberInboxInfo(notice, receiver, true) // 解码完整正文，不修改个人阅读状态。
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	return &membernoticepb.MemberNoticeDetailResponse{
		Notice: item, // 当前会员可见的完整通知与个人状态。
	}, nil
}
