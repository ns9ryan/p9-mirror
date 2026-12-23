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

type UnreadCountLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewUnreadCountLogic 创建通知业务逻辑，复用当前请求的上下文和日志。
func NewUnreadCountLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UnreadCountLogic {
	return &UnreadCountLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// UnreadCount 校验本站管理员身份和权限，再通过消息RPC统计未读通知。
func (l *UnreadCountLogic) UnreadCount() (resp *types.UnreadCountResponse, err error) {
	// 从本站Core核对当前管理员和未读接口权限，不接受请求指定其他用户或分站。
	ctx, err := inboxContext(l.ctx, l.svcCtx, l.Logger, "/admin/notice/unread", http.MethodGet)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 为本次未读统计设置5秒调用上限。
	defer cancel()
	// 调用本站消息RPC，只统计当前管理员未读通知。
	result, err := l.svcCtx.InboxRpc.Unread(ctx, &inboxpb.UnreadCountRequest{})
	if err != nil {
		return nil, err
	}
	return &types.UnreadCountResponse{
		Count: result.GetCount(), // 当前账号的未读数。
	}, nil
}
