package inboxservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/inboxpb"
)

type ClearLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewClearLogic 绑定当前管理员的请求上下文，构造时不写个人删除状态。
func NewClearLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ClearLogic {
	return &ClearLogic{
		ctx:    ctx,                   // 携带登录管理员身份及调用超时。
		svcCtx: svcCtx,                // 本服务数据库客户端。
		Logger: logx.WithContext(ctx), // 本次清空请求的业务日志。
	}
}

// 只清空当前管理员已有的有效通知，不删正文、不影响其他管理员及新接收通知。
func (l *ClearLogic) Clear(in *inboxpb.ClearNoticesRequest) (*inboxpb.NoticeActionResponse, error) {
	claims, err := inboxIdentity(l.ctx) // 只处理当前登录管理员，不信任外部用户或分站参数。
	if err != nil {
		return nil, err
	}
	// 事务内只写个人删除时间，未读直接清空不伪造阅读时间，也不删除共享正文。
	count, err := changeNotices(l.ctx, l.svcCtx.DB, claims, true)
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	return &inboxpb.NoticeActionResponse{
		Count: count, // 新隐藏的有效通知数，重复清空为0。
	}, nil
}
