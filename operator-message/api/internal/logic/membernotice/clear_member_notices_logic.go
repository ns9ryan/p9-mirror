// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package membernotice

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

type ClearMemberNoticesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 临时Token会员清空，只填个人删除时间，不删正文或伪造已读
func NewClearMemberNoticesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ClearMemberNoticesLogic {
	return &ClearMemberNoticesLogic{
		Logger: logx.WithContext(ctx), // 关联本次HTTP请求日志。
		ctx:    ctx,                   // 保留请求取消及超时。
		svcCtx: svcCtx,                // 复用已有非阻塞消息RPC客户端。
	}
}

// ClearMemberNotices 只隐藏本会员已有有效收件，正文、阅读时间和MQTT状态由RPC保留。
func (l *ClearMemberNoticesLogic) ClearMemberNotices(req *types.MemberInboxRequest) (resp *types.MemberNoticeActionResponse, err error) {
	identity, err := memberIdentity(l.ctx, l.svcCtx, req.OperatorCode, req.MemberID) // 从临时Token获取会员范围。
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(l.ctx, 5*time.Second) // 清空RPC最多5秒，超时可重试而不重复删除。
	defer cancel()
	// 直接调用消息RPC只填个人deleted_at，不物理删除、不伪造阅读、不改变其他会员状态。
	result, err := l.svcCtx.MemberNoticeRpc.ClearForMember(ctx, &membernoticepb.ClearMemberNoticesRequest{
		Identity: identity, // 仅清空临时Token声明会员的已有有效通知。
	})
	if err != nil {
		return nil, err
	}
	return &types.MemberNoticeActionResponse{
		Count: result.GetCount(), // 新清空数量；重复操作为0，之后新接收通知不受影响。
	}, nil
}
