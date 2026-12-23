// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"context"
	"net/http"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

type MemberNoticeRecordDetailLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 分站管理员查询本站会员通知完整正文和投递汇总，不改变阅读状态
func NewMemberNoticeRecordDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MemberNoticeRecordDetailLogic {
	return &MemberNoticeRecordDetailLogic{
		Logger: logx.WithContext(ctx), // 关联本次详情查询。
		ctx:    ctx,                   // 原访问令牌和取消信号。
		svcCtx: svcCtx,                // 复用本站Core及消息RPC。
	}
}

// MemberNoticeRecordDetail 核对固定详情权限后查询完整原文，不标记任何会员已读。
func (l *MemberNoticeRecordDetailLogic) MemberNoticeRecordDetail(req *types.MemberNoticeRecordDetailRequest) (*types.MemberNoticeRecordDetailResponse, error) {
	ctx, _, err := authenticate(l.ctx, l.svcCtx, l.Logger, "/admin/member-notice/detail", http.MethodGet)
	if err != nil {
		return nil, err
	}
	if l.svcCtx.MemberNoticeRpc == nil {
		return nil, status.Error(codes.Unavailable, "会员消息RPC未配置")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 仅限制当前查询，不改变连接或启动方式。
	defer cancel()
	// 直接调用消息RPC，校验本站归属并读取原文及同快照投递汇总。
	result, err := l.svcCtx.MemberNoticeRpc.DetailForOperator(ctx, &membernoticepb.MemberNoticeRecordDetailRequest{
		Id: req.Id, // 原通知ID，分站来自Core认证上下文。
	})
	if err != nil {
		return nil, err
	}
	item := toMemberRecord(result.GetNotice())               // 保留详情RPC提供的完整正文。
	lookupCtx, stop := context.WithTimeout(ctx, time.Second) // 发送人资料最多等待1秒，失败仍保留ID。
	defer stop()
	senders := make(map[int64]types.MemberNoticeSender)
	item.Sender = recordSender(lookupCtx, l.svcCtx, l.Logger, result.GetNotice().GetSenderId(), senders)
	return &types.MemberNoticeRecordDetailResponse{
		Notice: item, // 完整原文及原发送人，不改变阅读状态。
	}, nil
}
