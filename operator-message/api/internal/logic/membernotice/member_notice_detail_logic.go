// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package membernotice

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

type MemberNoticeDetailLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 临时Token会员详情，查询不自动标记已读
func NewMemberNoticeDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MemberNoticeDetailLogic {
	return &MemberNoticeDetailLogic{
		Logger: logx.WithContext(ctx), // 关联本次HTTP请求日志。
		ctx:    ctx,                   // 保留请求取消及超时。
		svcCtx: svcCtx,                // 复用已有非阻塞消息RPC客户端。
	}
}

// MemberNoticeDetail 直接查询本会员有效收件详情，不把查看动作当作已读。
func (l *MemberNoticeDetailLogic) MemberNoticeDetail(req *types.MemberNoticeDetailRequest) (resp *types.MemberNoticeDetailResponse, err error) {
	identity, err := memberIdentity(l.ctx, l.svcCtx, req.OperatorCode, req.MemberID) // 从临时Token获取会员范围。
	if err != nil {
		return nil, err
	}
	if req.Id <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	ctx, cancel := context.WithTimeout(l.ctx, 5*time.Second) // 详情RPC最多5秒，超时不退出进程。
	defer cancel()
	// 直接调用消息RPC核对会员收件及有效期，返回完整正文，不自动保存阅读时间。
	result, err := l.svcCtx.MemberNoticeRpc.DetailForMember(ctx, &membernoticepb.MemberNoticeDetailRequest{
		Identity: identity, // 临时Token声明的会员范围。
		Id:       req.Id,   // member_notice主键，与MQTT提醒一致。
	})
	if err != nil {
		return nil, err
	}
	return &types.MemberNoticeDetailResponse{
		Notice: toMemberNotice(result.GetNotice()), // 保留全部语言和当前会员已读状态。
	}, nil
}
