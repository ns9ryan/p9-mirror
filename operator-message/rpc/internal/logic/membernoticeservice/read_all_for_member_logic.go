package membernoticeservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

// ReadAllForMemberLogic 只标记该会员已有有效未读，不重新创建接收关系。
type ReadAllForMemberLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewReadAllForMemberLogic 构造当前请求逻辑，此处尚未执行更新。
func NewReadAllForMemberLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadAllForMemberLogic {
	return &ReadAllForMemberLogic{
		ctx:    ctx,                   // 当前内部请求及取消信号。
		svcCtx: svcCtx,                // 本服务接收记录数据库。
		Logger: logx.WithContext(ctx), // 批量已读操作日志。
	}
}

// ReadAllForMember 一条UPDATE补齐当前有效未读，保留首次阅读时间且不恢复已清空收件。
func (l *ReadAllForMemberLogic) ReadAllForMember(in *membernoticepb.ReadAllMemberNoticesRequest) (*membernoticepb.MemberNoticeActionResponse, error) {
	if err := validateMemberInbox(in.GetIdentity()); err != nil { // 内部参数不是登录证明，后续HTTP再接认证。
		return nil, err
	}
	count, err := changeMemberInbox(l.ctx, l.svcCtx.DB, in.Identity, false) // 复用有效范围，只写空的read_at。
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	return &membernoticepb.MemberNoticeActionResponse{
		Count: count, // 原子更新成功后的新增已读数，重复操作为0。
	}, nil
}
