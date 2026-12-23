// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"context"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
	"oa.98ent.com/p9/operator-message/pkg/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateMemberNoticeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewCreateMemberNoticeLogic 绑定管理员请求上下文，创建通知时再调用下游服务。
func NewCreateMemberNoticeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateMemberNoticeLogic {
	return &CreateMemberNoticeLogic{
		Logger: logx.WithContext(ctx), // 关联本次创建请求的日志。
		ctx:    ctx,                   // 保留管理员身份与请求取消信号。
		svcCtx: svcCtx,                // 复用本站认证、会员与消息 RPC 客户端。
	}
}

// CreateMemberNotice 先核对本站管理员，再检查重复请求和接收会员；成功只表示事务保存。
func (l *CreateMemberNoticeLogic) CreateMemberNotice(req *types.CreateMemberNoticeRequest) (*types.CreateMemberNoticeResponse, error) {
	ctx, cancel := context.WithTimeout(l.ctx, 30*time.Second) // 整个创建最多30秒，包含认证、会员校验和保存。
	defer cancel()
	// 复用现有本站Core认证，固定校验会员通知创建路径，不接受请求传来的发送人或分站。
	ctx, _, err := authenticate(ctx, l.svcCtx, l.Logger, "/admin/member-notice/create", http.MethodPost)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "通知不能为空")
	}
	prepared, _, err := membernotice.Prepare(memberNoticeInput(req)) // 与RPC共用校验，先拒绝重复ID及无效内容。
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	in := memberNoticeRequest(prepared) // 从已规范化请求构造RPC参数，不重复映射原HTTP字段。
	if l.svcCtx.MemberNoticeRpc == nil {
		return nil, status.Error(codes.Unavailable, "分站消息RPC未配置")
	}
	// 先查询原结果，已创建请求不再次依赖CRM、也不重新检查已经过去的计划时间。
	checkCtx, stop := context.WithTimeout(ctx, 5*time.Second) // 最多等待 5 秒核对原请求。
	check, err := l.svcCtx.MemberNoticeRpc.CheckCreate(checkCtx, in)
	stop()
	if err != nil {
		return nil, err
	}
	result := check.GetResult()
	if !check.GetFound() {
		if err = membernotice.ValidateTime(prepared, time.Now()); err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		// 直接调用本站CRM验证每个会员，任一不存在或查询失败都不保存部分接收范围。
		if err = l.validateMembers(ctx, prepared.MemberIDs); err != nil {
			return nil, err
		}
		saveCtx, finish := context.WithTimeout(ctx, 5*time.Second) // 校验完成后只给本服务保存最多5秒。
		result, err = l.svcCtx.MemberNoticeRpc.Create(saveCtx, in)
		finish()
		if err != nil {
			return nil, err
		}
	}
	if result.GetMessageId() <= 0 || result.GetReceiverCount() != int64(len(prepared.MemberIDs)) {
		return nil, status.Error(codes.Internal, "会员通知创建结果无效")
	}
	return &types.CreateMemberNoticeResponse{
		MessageID:     result.MessageId,     // 已提交正文的本服务ID。
		ReceiverCount: result.ReceiverCount, // 原接收会员数，不代表已发送数量。
		IsDuplicate:   result.IsDuplicate,   // 同编号同内容返回原结果。
	}, nil
}

// validateMembers 通过原CRM详情RPC核对本站接收会员，最多8个在途查询，每次最多3秒。
func (l *CreateMemberNoticeLogic) validateMembers(ctx context.Context, ids []int64) error {
	if l.svcCtx.MemberRpc == nil {
		return status.Error(codes.Unavailable, "本站CRM未配置，无法核对接收会员")
	}
	group, queryCtx := errgroup.WithContext(ctx)
	group.SetLimit(8) // 有界并发；成员上限由共享校验限制到1000，避免无界goroutine。
	for _, id := range ids {
		if queryCtx.Err() != nil {
			break
		}
		group.Go(func() error {
			callCtx, cancel := context.WithTimeout(queryCtx, 3*time.Second) // 每名会员查询超时不自动重试。
			defer cancel()
			// CRM使用已认证管理员上下文的operator_code隔离，不直接查询其他服务数据库。
			result, err := l.svcCtx.MemberRpc.GetDetail(callCtx, &memberpb.GetMemberDetailRequest{
				MemberId: id, // 前端选择的会员数据库ID，不是账号或12位会员编号。
			})
			if err != nil {
				if status.Code(err) == codes.NotFound {
					return status.Error(codes.NotFound, "接收会员不存在或不属于本站")
				}
				l.Errorw("创建会员通知时查询本站CRM失败", logx.Field("member_id", id), logx.Field("code", status.Code(err)))
				return status.Error(codes.Unavailable, "暂时无法核对接收会员，请稍后重试")
			}
			if result.GetId() != id {
				return status.Error(codes.NotFound, "接收会员不存在或不属于本站")
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	return ctx.Err() // 请求取消或截止后不得继续保存，避免校验范围不完整。
}

// memberNoticeInput 映射到共享校验结构，不把认证信息交给前端指定。
func memberNoticeInput(req *types.CreateMemberNoticeRequest) membernotice.CreateRequest {
	in := membernotice.CreateRequest{
		RequestNo:   req.RequestNo,   // 前端本次提交的去重编号。
		MemberIDs:   req.MemberIDs,   // 原始接收会员范围。
		ScheduledAt: req.ScheduledAt, // 毫秒计划时间，0立即。
		ExpiresAt:   req.ExpiresAt,   // 毫秒有效期，0不过期。
	}
	for _, text := range req.Titles {
		in.Titles = append(in.Titles, membernotice.Text{
			LanguageCode: text.LanguageCode, // 标题语言编码。
			Text:         text.Text,         // 标题原文。
		})
	}
	for _, text := range req.Contents {
		in.Contents = append(in.Contents, membernotice.Text{
			LanguageCode: text.LanguageCode, // 正文语言，与标题对应。
			Text:         text.Text,         // 正文原文。
		})
	}
	return in
}

// memberNoticeRequest 转换为本服务RPC请求；没有跨服务Proto导入或其他业务实现。
func memberNoticeRequest(req *membernotice.CreateRequest) *membernoticepb.CreateMemberNoticeRequest {
	in := &membernoticepb.CreateMemberNoticeRequest{
		RequestNo:   req.RequestNo,   // 原创建编号。
		MemberIds:   req.MemberIDs,   // API校验的本站接收会员ID。
		ScheduledAt: req.ScheduledAt, // Unix毫秒，0立即。
		ExpiresAt:   req.ExpiresAt,   // Unix毫秒，0不过期。
	}
	for _, text := range req.Titles {
		in.Titles = append(in.Titles, &membernoticepb.NoticeText{
			LanguageCode: text.LanguageCode, // 标题语言。
			Text:         text.Text,         // 原始标题。
		})
	}
	for _, text := range req.Contents {
		in.Contents = append(in.Contents, &membernoticepb.NoticeText{
			LanguageCode: text.LanguageCode, // 正文语言。
			Text:         text.Text,         // 原始正文。
		})
	}
	return in
}
