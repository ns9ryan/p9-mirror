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

type ReadNoticeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewReadNoticeLogic 创建通知业务逻辑，复用当前请求的上下文和日志。
func NewReadNoticeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadNoticeLogic {
	return &ReadNoticeLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// ReadNotice 校验本站管理员身份和权限，再通过消息RPC幂等保存首次已读时间。
func (l *ReadNoticeLogic) ReadNotice(req *types.ReadNoticeRequest) (resp *types.ReadNoticeResponse, err error) {
	// 先经本站Core核对身份和已读接口权限，再把管理员身份传给消息RPC。
	ctx, err := inboxContext(l.ctx, l.svcCtx, l.Logger, "/admin/notice/read", http.MethodPost)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 本次保存RPC最多等待5秒，超时仍可按原ID幂等重试。
	defer cancel()
	// 调用本站消息RPC，仅写入当前管理员首次已读记录。
	result, err := l.svcCtx.InboxRpc.Read(ctx, &inboxpb.ReadNoticeRequest{
		Id: req.Id, // 通知ID，不能指定其他管理员。
	})
	if err != nil {
		return nil, err
	}
	return &types.ReadNoticeResponse{
		ReadAt: result.GetReadAt(), // 重复标记返回首次阅读时间。
	}, nil
}
