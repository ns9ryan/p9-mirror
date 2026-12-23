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

type ListNoticesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewListNoticesLogic 创建通知业务逻辑，复用当前请求的上下文和日志。
func NewListNoticesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListNoticesLogic {
	return &ListNoticesLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// ListNotices 校验本站管理员身份和权限，再通过消息RPC分页查询通知。
func (l *ListNoticesLogic) ListNotices(req *types.ListNoticesRequest) (resp *types.ListNoticesResponse, err error) {
	// 复用本站Core身份和权限校验，返回携带分站、管理员身份的RPC上下文。
	ctx, err := inboxContext(l.ctx, l.svcCtx, l.Logger, "/admin/notice/list", http.MethodPost)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 仅限制本次消息查询，超时不退出API进程。
	defer cancel()
	// 调用本站消息RPC分页查询；分页默认值及上限由RPC统一处理。
	result, err := l.svcCtx.InboxRpc.List(ctx, &inboxpb.ListNoticesRequest{
		Page:     req.Page,     // 请求页码。
		PageSize: req.PageSize, // 每页数量。
	})
	if err != nil {
		return nil, err
	}
	resp = &types.ListNoticesResponse{
		List:  make([]types.NoticeInfo, 0, len(result.GetList())), // 空列表保持[]。
		Total: result.GetTotal(),                                  // 总数量，不是当前页长度。
	}
	for _, item := range result.GetList() {
		// 转换多语言标题和个人已读状态；这里只组装响应，不修改已读记录。
		resp.List = append(resp.List, toNotice(item))
	}
	return resp, nil
}
