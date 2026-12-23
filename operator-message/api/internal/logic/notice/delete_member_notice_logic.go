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

type DeleteMemberNoticeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 分站管理员软删除本站会员通知并停止待发送提醒，重复删除返回首次结果
func NewDeleteMemberNoticeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteMemberNoticeLogic {
	return &DeleteMemberNoticeLogic{
		Logger: logx.WithContext(ctx), // 关联本次删除日志。
		ctx:    ctx,                   // 原访问令牌和取消信号。
		svcCtx: svcCtx,                // 复用本站Core及消息RPC。
	}
}

// DeleteMemberNotice 校验本站管理员及独立删除权限，RPC事务提交后才返回删除成功。
func (l *DeleteMemberNoticeLogic) DeleteMemberNotice(req *types.DeleteMemberNoticeRequest) (*types.DeleteMemberNoticeResponse, error) {
	ctx, _, err := authenticate(l.ctx, l.svcCtx, l.Logger, "/admin/member-notice/delete", http.MethodPost)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Id <= 0 {
		return nil, status.Error(codes.InvalidArgument, "通知ID须为正整数")
	}
	if l.svcCtx.MemberNoticeRpc == nil {
		return nil, status.Error(codes.Unavailable, "会员消息RPC未配置")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 删除最多等待5秒，超时可沿用原ID重试核对。
	defer cancel()
	// 直接调用消息RPC，按认证分站软删除正文并停止待发送提醒，不调用CRM或MQTT。
	result, err := l.svcCtx.MemberNoticeRpc.DeleteForOperator(ctx, &membernoticepb.DeleteMemberNoticeRequest{
		Id: req.Id, // 原通知ID，分站及删除管理员来自Core认证上下文。
	})
	if err != nil {
		return nil, err
	}
	return &types.DeleteMemberNoticeResponse{
		Id:          result.GetId(),          // 原通知ID，不物理删除正文。
		DeletedAt:   result.GetDeletedAt(),   // 首次删除Unix毫秒。
		IsDuplicate: result.GetIsDuplicate(), // 重试不覆盖首次删除时间或管理员。
	}, nil
}
