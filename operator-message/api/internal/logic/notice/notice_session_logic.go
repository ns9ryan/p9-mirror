// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"context"
	"net/http"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
)

type NoticeSessionLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewNoticeSessionLogic 创建通知会话逻辑，复用当前请求的上下文和日志。
func NewNoticeSessionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *NoticeSessionLogic {
	return &NoticeSessionLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// NoticeSession 校验原登录令牌和通知权限，返回Cookie有效期；Cookie由Handler写入。
func (l *NoticeSessionLogic) NoticeSession() (resp *types.NoticeSessionResponse, err error) {
	// 使用本站Core验证原登录令牌及通知WS权限，不修改Core登录或延长令牌。
	claims, err := l.sessionIdentity() // 依次核对会话及WS两项权限，不另建账号或新的登录令牌。
	if err != nil {
		return nil, err
	}
	return &types.NoticeSessionResponse{
		ExpiresAt: claims.ExpiresAt, // 与原访问令牌同时失效。
	}, nil
}

// sessionIdentity 设置Cookie前先核对建立会话和连接WS两项权限。
func (l *NoticeSessionLogic) sessionIdentity() (*ctxdata.Claims, error) {
	if _, _, err := authenticate(l.ctx, l.svcCtx, l.Logger, "/admin/notice/session", http.MethodPost); err != nil {
		return nil, err
	}
	_, claims, err := authenticate(l.ctx, l.svcCtx, l.Logger, "/admin/notice/ws", http.MethodGet)
	return claims, err
}
