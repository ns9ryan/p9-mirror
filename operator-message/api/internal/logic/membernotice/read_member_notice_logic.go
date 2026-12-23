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

type ReadMemberNoticeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 临时Token会员单条已读，保留首次时间
func NewReadMemberNoticeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadMemberNoticeLogic {
	return &ReadMemberNoticeLogic{
		Logger: logx.WithContext(ctx), // 关联本次HTTP请求日志。
		ctx:    ctx,                   // 保留请求取消及超时。
		svcCtx: svcCtx,                // 复用已有非阻塞消息RPC客户端。
	}
}

// ReadMemberNotice 直接调用消息RPC保存该会员首次阅读时间，不修改其他会员。
func (l *ReadMemberNoticeLogic) ReadMemberNotice(req *types.ReadMemberNoticeRequest) (resp *types.ReadMemberNoticeResponse, err error) {
	identity, err := memberIdentity(l.ctx, l.svcCtx, req.OperatorCode, req.MemberID) // 从临时Token获取会员范围。
	if err != nil {
		return nil, err
	}
	if req.Id <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	ctx, cancel := context.WithTimeout(l.ctx, 5*time.Second) // 标记已读RPC最多5秒；超时可按原ID重试。
	defer cancel()
	// 直接调用消息RPC幂等补首次阅读时间，重复操作保持原值，不恢复已清空通知。
	result, err := l.svcCtx.MemberNoticeRpc.ReadForMember(ctx, &membernoticepb.ReadMemberNoticeRequest{
		Identity: identity, // 只修改临时Token声明的会员。
		Id:       req.Id,   // member_notice主键，RPC同时核对收件归属。
	})
	if err != nil {
		return nil, err
	}
	return &types.ReadMemberNoticeResponse{
		ReadAt: result.GetReadAt(), // 数据库保存的首次阅读Unix毫秒。
	}, nil
}
