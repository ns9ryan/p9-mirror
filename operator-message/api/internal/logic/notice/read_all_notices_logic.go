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

type ReadAllNoticesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewReadAllNoticesLogic 绑定本次请求的认证上下文和日志，不在构造时查询或写库。
func NewReadAllNoticesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadAllNoticesLogic {
	return &ReadAllNoticesLogic{
		Logger: logx.WithContext(ctx), // 沿用本次请求日志。
		ctx:    ctx,                   // 原始登录令牌及请求生命周期。
		svcCtx: svcCtx,                // 本站Core和消息RPC客户端。
	}
}

// ReadAllNotices 校验本站身份和独立接口权限，再调用消息RPC批量保存阅读状态。
func (l *ReadAllNoticesLogic) ReadAllNotices() (resp *types.NoticeActionResponse, err error) {
	ctx, err := inboxContext(l.ctx, l.svcCtx, l.Logger, "/admin/notice/read-all", http.MethodPost)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 最多等待5秒，失败或结果未知可重复调用。
	defer cancel()
	// 直接调用本站消息RPC，不循环调用单条HTTP接口，操作范围只取认证身份。
	result, err := l.svcCtx.InboxRpc.ReadAll(ctx, &inboxpb.ReadAllNoticesRequest{})
	if err != nil {
		return nil, err
	}
	return &types.NoticeActionResponse{
		Count: result.GetCount(), // 本次新标记数量，前端成功后刷新列表和未读数。
	}, nil
}
