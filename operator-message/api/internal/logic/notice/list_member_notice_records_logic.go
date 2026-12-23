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

type ListMemberNoticeRecordsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 分站管理员查询本站会员通知发送记录，须登录及独立列表权限，只读统计投递和阅读结果
func NewListMemberNoticeRecordsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMemberNoticeRecordsLogic {
	return &ListMemberNoticeRecordsLogic{
		Logger: logx.WithContext(ctx), // 关联当前请求日志。
		ctx:    ctx,                   // 原访问令牌和取消信号。
		svcCtx: svcCtx,                // 复用本站Core与消息RPC客户端。
	}
}

// ListMemberNoticeRecords 校验本站管理员身份及列表权限，只读调用会员消息RPC。
func (l *ListMemberNoticeRecordsLogic) ListMemberNoticeRecords(req *types.ListMemberNoticeRecordsRequest) (*types.ListMemberNoticeRecordsResponse, error) {
	ctx, _, err := authenticate(l.ctx, l.svcCtx, l.Logger, "/admin/member-notice/list", http.MethodPost)
	if err != nil {
		return nil, err
	}
	if l.svcCtx.MemberNoticeRpc == nil {
		return nil, status.Error(codes.Unavailable, "会员消息RPC未配置")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // 只限制本次列表查询，不改变启动依赖。
	defer cancel()
	// 直接调用消息RPC；分站来自认证上下文，RPC负责搜索、分页和投递及阅读汇总。
	result, err := l.svcCtx.MemberNoticeRpc.ListForOperator(ctx, &membernoticepb.ListMemberNoticeRecordsRequest{
		Page:         req.Page,         // 页码由RPC补默认值。
		PageSize:     req.PageSize,     // 最大100，由RPC统一限制。
		SearchField:  req.SearchField,  // 标题或正文。
		Keyword:      req.Keyword,      // 原完整文字搜索。
		LanguageCode: req.LanguageCode, // 原创建语言。
		Status:       req.Status,       // 四类汇总发送状态。
		CreatedFrom:  req.CreatedFrom,  // 所选时间起点毫秒。
		CreatedTo:    req.CreatedTo,    // 所选时间终点毫秒。
		TimeField:    req.TimeField,    // 创建或计划发送时间。
	})
	if err != nil {
		return nil, err
	}
	response := &types.ListMemberNoticeRecordsResponse{
		List:  make([]types.MemberNoticeRecord, 0, len(result.GetList())), // 空页返回[]。
		Total: result.GetTotal(),                                          // 筛选后的通知总数。
	}
	lookupCtx, stop := context.WithTimeout(ctx, time.Second) // 当前页管理员资料共用1秒预算，不拖垮列表。
	defer stop()
	senders := make(map[int64]types.MemberNoticeSender)
	for _, item := range result.GetList() {
		record := toMemberRecord(item)                                                           // 只转换RPC结果，不恢复被截断正文。
		record.Sender = recordSender(lookupCtx, l.svcCtx, l.Logger, item.GetSenderId(), senders) // 从本站Core补充原发送人资料。
		response.List = append(response.List, record)
	}
	return response, nil
}
