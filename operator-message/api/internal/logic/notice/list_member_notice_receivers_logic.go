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

type ListMemberNoticeReceiversLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 分站管理员分页查询本站会员通知原接收对象及各自投递和阅读结果
func NewListMemberNoticeReceiversLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMemberNoticeReceiversLogic {
	return &ListMemberNoticeReceiversLogic{
		Logger: logx.WithContext(ctx), // 关联接收明细查询。
		ctx:    ctx,                   // 原访问令牌及取消信号。
		svcCtx: svcCtx,                // 复用本站Core及消息RPC。
	}
}

// ListMemberNoticeReceivers 校验本站管理员及明细权限，只读查询原会员投递和个人状态。
func (l *ListMemberNoticeReceiversLogic) ListMemberNoticeReceivers(req *types.ListMemberNoticeReceiversRequest) (*types.ListMemberNoticeReceiversResponse, error) {
	ctx, _, err := authenticate(l.ctx, l.svcCtx, l.Logger, "/admin/member-notice/receivers", http.MethodPost)
	if err != nil {
		return nil, err
	}
	if l.svcCtx.MemberNoticeRpc == nil {
		return nil, status.Error(codes.Unavailable, "会员消息RPC未配置")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 明细查询最多5秒，不引入启动依赖。
	defer cancel()
	// 直接调用消息RPC，先核对原通知属于本站，再分页读取原接收关系。
	result, err := l.svcCtx.MemberNoticeRpc.ReceiversForOperator(ctx, &membernoticepb.ListMemberNoticeReceiversRequest{
		Id:       req.Id,       // 原通知ID。
		Page:     req.Page,     // 非正页码从1开始。
		PageSize: req.PageSize, // 默认20，最大100。
	})
	if err != nil {
		return nil, err
	}
	response := &types.ListMemberNoticeReceiversResponse{
		List:  make([]types.MemberNoticeReceiver, 0, len(result.GetList())), // 空页返回[]。
		Total: result.GetTotal(),                                            // 原通知接收关系数。
	}
	for _, item := range result.GetList() {
		response.List = append(response.List, types.MemberNoticeReceiver{
			MemberID:      item.GetMemberId(),      // 本站原接收会员ID。
			Status:        item.GetStatus(),        // MQTT提醒状态，不代表会员收到。
			AttemptCount:  item.GetAttemptCount(),  // 发布次数，含首次。
			ErrorMessage:  item.GetErrorMessage(),  // RPC转换后的通用原因。
			BrokerAckedAt: item.GetBrokerAckedAt(), // Broker确认Unix毫秒。
			ReadAt:        item.GetReadAt(),        // 首次阅读Unix毫秒。
			ClearedAt:     item.GetClearedAt(),     // 会员个人清空Unix毫秒。
		})
	}
	return response, nil
}
