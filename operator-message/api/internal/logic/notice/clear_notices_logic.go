// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"context"
	"net/http"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/inboxpb"
)

type ClearNoticesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewClearNoticesLogic 绑定当前请求的日志和身份，不在构造时清空通知。
func NewClearNoticesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ClearNoticesLogic {
	return &ClearNoticesLogic{
		Logger: logx.WithContext(ctx), // 复用当前请求日志。
		ctx:    ctx,                   // 当前令牌及请求取消信号。
		svcCtx: svcCtx,                // 本站认证和通知RPC客户端。
	}
}

// ClearNotices 核对本站身份和清空权限，再通过消息RPC保存当前账号的个人删除状态。
func (l *ClearNoticesLogic) ClearNotices() (resp *types.NoticeActionResponse, err error) {
	ctx, err := inboxContext(l.ctx, l.svcCtx, l.Logger, "/admin/notice/clear", http.MethodPost)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 最多等待5秒，超时或结果未知时允许幂等重试。
	defer cancel()
	// 直接调用本站消息RPC，不删除正文、不伪造已读，也不影响其他管理员。
	result, err := l.svcCtx.InboxRpc.Clear(ctx, &inboxpb.ClearNoticesRequest{})
	if err != nil {
		return nil, err
	}
	return &types.NoticeActionResponse{
		Count: result.GetCount(), // 本次新隐藏数量，前端成功后刷新列表和未读数。
	}, nil
}
