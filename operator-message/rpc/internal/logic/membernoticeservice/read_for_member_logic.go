package membernoticeservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/rpc/ent/membernoticereceiver"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

// ReadForMemberLogic 幂等保存单条收件的首次阅读时间，内部范围不等于会员登录认证。
type ReadForMemberLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewReadForMemberLogic 关联当前RPC上下文，不在构造时查询或修改状态。
func NewReadForMemberLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadForMemberLogic {
	return &ReadForMemberLogic{
		ctx:    ctx,                   // 当前请求及取消信号。
		svcCtx: svcCtx,                // 本服务接收记录数据库。
		Logger: logx.WithContext(ctx), // 阅读状态处理日志。
	}
}

// ReadForMember 只给该会员有效且未读的记录补时间，重复及并发请求保留首次值。
func (l *ReadForMemberLogic) ReadForMember(in *membernoticepb.ReadMemberNoticeRequest) (*membernoticepb.ReadMemberNoticeResponse, error) {
	if err := validateMemberInbox(in.GetIdentity()); err != nil { // 校验后端范围，不调用管理员认证。
		return nil, err
	}
	if in.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	now := time.Now().UTC().Truncate(time.Millisecond) // 本次有效期检查和首次阅读使用同一UTC毫秒时间。
	// 在UPDATE内同时核对本人、分站、发送及有效期；清空或已读记录不会被覆盖，也不新增关系。
	_, err := l.svcCtx.DB.MemberNoticeReceiver.Update().
		Where(memberInboxFilter(in.Identity, now), membernoticereceiver.NoticeIDEQ(in.Id),
				membernoticereceiver.ReadAtIsNil()).
		SetReadAt(now). // 只补首次阅读，不写删除或MQTT字段。
		Save(l.ctx)
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	// 重新查询实际保存值；若期间被清空则返回不存在，不恢复通知或误报已读成功。
	row, err := visibleMemberInbox(l.svcCtx.DB, in.Identity, now).
		Where(membernoticereceiver.NoticeIDEQ(in.Id)).
		Select(membernoticereceiver.FieldID, membernoticereceiver.FieldReadAt).
		Only(l.ctx)
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	if row.ReadAt == nil {
		l.Error("会员通知标记后缺少阅读时间")
		return nil, status.Error(codes.Internal, "会员通知阅读状态无效，请稍后重试")
	}
	return &membernoticepb.ReadMemberNoticeResponse{
		ReadAt: row.ReadAt.UnixMilli(), // 返回持久化首次时间，重复调用不刷新。
	}, nil
}
