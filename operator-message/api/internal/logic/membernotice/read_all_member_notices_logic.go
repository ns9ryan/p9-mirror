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

type ReadAllMemberNoticesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 临时Token会员全部已读，只更新有效未读，不恢复已清空通知
func NewReadAllMemberNoticesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadAllMemberNoticesLogic {
	return &ReadAllMemberNoticesLogic{
		Logger: logx.WithContext(ctx), // 关联本次HTTP请求日志。
		ctx:    ctx,                   // 保留请求取消及超时。
		svcCtx: svcCtx,                // 复用已有非阻塞消息RPC客户端。
	}
}

// ReadAllMemberNotices 标记本会员全部有效未读，数据库原子更新由消息RPC负责。
func (l *ReadAllMemberNoticesLogic) ReadAllMemberNotices(req *types.MemberInboxRequest) (resp *types.MemberNoticeActionResponse, err error) {
	identity, err := memberIdentity(l.ctx, l.svcCtx, req.OperatorCode, req.MemberID) // 从临时Token获取会员范围。
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(l.ctx, 5*time.Second) // 批量已读RPC最多5秒，超时不退出API。
	defer cancel()
	// 直接调用消息RPC原子更新已有有效未读；保留首次时间，不处理其他会员或未来通知。
	result, err := l.svcCtx.MemberNoticeRpc.ReadAllForMember(ctx, &membernoticepb.ReadAllMemberNoticesRequest{
		Identity: identity, // 只更新临时Token声明会员的有效未读收件。
	})
	if err != nil {
		return nil, err
	}
	return &types.MemberNoticeActionResponse{
		Count: result.GetCount(), // 原子更新完成后的新增已读数，重复操作为0。
	}, nil
}
