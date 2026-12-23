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

type MemberUnreadCountLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 临时Token会员未读数，排除清空、过期及尚未发送的通知
func NewMemberUnreadCountLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MemberUnreadCountLogic {
	return &MemberUnreadCountLogic{
		Logger: logx.WithContext(ctx), // 关联本次HTTP请求日志。
		ctx:    ctx,                   // 保留请求取消及超时。
		svcCtx: svcCtx,                // 复用已有非阻塞消息RPC客户端。
	}
}

// MemberUnreadCount 查询本会员有效未读数量，不创建或修改收件状态。
func (l *MemberUnreadCountLogic) MemberUnreadCount(req *types.MemberInboxQueryRequest) (resp *types.MemberUnreadCountResponse, err error) {
	identity, err := memberIdentity(l.ctx, l.svcCtx, req.OperatorCode, req.MemberID) // 从临时Token获取会员范围。
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(l.ctx, 5*time.Second) // 未读统计RPC最多5秒。
	defer cancel()
	// 直接调用消息RPC统计有效未读；清空、过期及尚未发送由RPC排除，不写库。
	result, err := l.svcCtx.MemberNoticeRpc.UnreadForMember(ctx, &membernoticepb.MemberUnreadCountRequest{
		Identity: identity, // 仅临时Token声明的分站和会员。
	})
	if err != nil {
		return nil, err
	}
	return &types.MemberUnreadCountResponse{
		Count: result.GetCount(), // 本会员有效未读总数，与MQTT提醒状态无关。
	}, nil
}
