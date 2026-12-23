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

type NoticeDetailLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewNoticeDetailLogic 创建通知业务逻辑，复用当前请求的上下文和日志。
func NewNoticeDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *NoticeDetailLogic {
	return &NoticeDetailLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// NoticeDetail 校验本站管理员身份和权限，再通过消息RPC只读查询通知详情。
func (l *NoticeDetailLogic) NoticeDetail(req *types.NoticeDetailRequest) (resp *types.NoticeDetailResponse, err error) {
	// 复用本站Core校验当前访问令牌和详情权限，目标分站来自登录身份。
	ctx, err := inboxContext(l.ctx, l.svcCtx, l.Logger, "/admin/notice/detail", http.MethodGet)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 本次详情RPC最多等待5秒，返回后立即释放资源。
	defer cancel()
	// 调用本站消息RPC，只读查询详情，不自动标记已读。
	result, err := l.svcCtx.InboxRpc.Detail(ctx, &inboxpb.NoticeDetailRequest{
		Id: req.Id, // 本地通知ID，RPC再次核对分站归属。
	})
	if err != nil {
		return nil, err
	}
	return &types.NoticeDetailResponse{
		Notice: toNotice(result.GetNotice()), // 当前账号可见详情。
	}, nil
}
