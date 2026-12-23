package inboxservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/inboxpb"
)

type ReadAllLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewReadAllLogic 复用当前请求上下文和日志，构造时不执行批量操作。
func NewReadAllLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadAllLogic {
	return &ReadAllLogic{
		ctx:    ctx,                   // 携带管理员身份和请求取消信号。
		svcCtx: svcCtx,                // 本服务数据库客户端。
		Logger: logx.WithContext(ctx), // 关联本次请求的业务日志。
	}
}

// 批量保存当前管理员全部有效未读通知的首次阅读时间，失败整次回滚。
func (l *ReadAllLogic) ReadAll(in *inboxpb.ReadAllNoticesRequest) (*inboxpb.NoticeActionResponse, error) {
	claims, err := inboxIdentity(l.ctx) // 分站和管理员只取API认证上下文，不接受请求指定。
	if err != nil {
		return nil, err
	}
	// 在事务快照内批量标记有效未读，保留首次阅读时间，不恢复清空通知。
	count, err := changeNotices(l.ctx, l.svcCtx.DB, claims, false)
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	return &inboxpb.NoticeActionResponse{
		Count: count, // 事务提交成功后才返回新标记数量，重复操作为0。
	}, nil
}
