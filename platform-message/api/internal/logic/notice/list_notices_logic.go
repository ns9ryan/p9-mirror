// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/core/rpc/coreclient"
	"oa.98ent.com/p9/platform-message/api/internal/svc"
	"oa.98ent.com/p9/platform-message/api/internal/types"
	"oa.98ent.com/p9/platform-message/rpc/pb/message"
	"oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/operatorpb"
)

type ListNoticesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 总站官方通知发送记录列表，须总站访问令牌和列表接口权限
func NewListNoticesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListNoticesLogic {
	return &ListNoticesLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListNoticesLogic) ListNotices(req *types.ListNoticesRequest) (resp *types.ListNoticesResponse, err error) {
	// 复用Core认证，但只检查列表接口权限；不因为有创建权限就放行查询。
	l.ctx, err = noticeContext(l.ctx, l.svcCtx, "/admin/notice/list")
	if err != nil {
		return nil, err
	}
	// 直接调用platform-message RPC；本API不访问消息数据库或修改投递状态。
	result, err := l.svcCtx.NoticeRpc.List(l.ctx, &message.ListNoticesRequest{
		Page:        req.Page,        // 页码由RPC统一补默认值。
		PageSize:    req.PageSize,    // RPC限制最大100。
		SearchField: req.SearchField, // 标题或正文。
		Keyword:     req.Keyword,     // 任一语言完整文字搜索。
		Type:        req.Type,        // 空值或official。
		Status:      req.Status,      // 页面三类发送状态，0全部。
	})
	if err != nil {
		return nil, err
	}
	resp = &types.ListNoticesResponse{
		List:  make([]types.NoticeRecord, 0, len(result.GetList())), // 空页保持[]。
		Total: result.GetTotal(),                                    // 已应用全部筛选的总数。
	}
	// 当前名称是辅助展示：全页共用1秒预算和缓存，资料故障回退ID/编码，不拖垮记录查询。
	lookupCtx, cancel := context.WithTimeout(l.ctx, time.Second)
	defer cancel()
	users := make(map[int64]types.NoticeSenderInfo)
	operators := make(map[int64]string)
	for _, item := range result.GetList() {
		record := toRecord(item) // 转换消息RPC快照，正文仍为摘要，不再次查询正文或写库。
		record.Sender = l.senderInfo(lookupCtx, item.GetSenderId(), users)
		for index := range record.Receivers.List {
			receiver := &record.Receivers.List[index]
			receiver.OperatorName = l.operatorName(lookupCtx, receiver, operators)
		}
		resp.List = append(resp.List, record)
	}
	return resp, nil
}

// toRecord 逐字段转换记录和聚合结果，接收范围保留快照，不重新展开全部分站。
func toRecord(item *message.NoticeRecord) types.NoticeRecord {
	receivers := item.GetReceivers()
	delivery := item.GetDelivery()
	return types.NoticeRecord{
		Id:                item.GetId(),                    // 总站通知ID。
		Type:              item.GetType(),                  // 官方通知。
		Titles:            recordTexts(item.GetTitles()),   // 原多语言标题。
		Contents:          recordTexts(item.GetContents()), // 列表正文摘要。
		ContentsTruncated: item.GetContentsTruncated(),     // 说明摘要是否截断。
		Receivers: types.NoticeReceiverSummary{
			IsAll:   receivers.GetIsAll(),               // 创建时的全部选项。
			Count:   receivers.GetCount(),               // 全部实际接收数量。
			List:    receiverInfos(receivers.GetList()), // 前5个对象，保留空数组。
			HasMore: receivers.GetHasMore(),             // 还有未返回的对象。
		},
		Delivery: types.NoticeDeliverySummary{
			PendingCount: delivery.GetPendingCount(), // 待发送、等待回执及重试数量。
			SentCount:    delivery.GetSentCount(),    // 分站已确认保存数量。
			FailedCount:  delivery.GetFailedCount(),  // 失败数量，包含过期。
			ExpiredCount: delivery.GetExpiredCount(), // 其中过期未送达数量。
		},
		Status: item.GetStatus(), // RPC汇总的三类状态。
		Sender: types.NoticeSenderInfo{
			Id: item.GetSenderId(), // 名称由下方已有Core接口补充，不使用本次查询者替代。
		},
		CreatedAt:   item.GetCreatedAt(),   // 创建Unix毫秒。
		UpdatedAt:   item.GetUpdatedAt(),   // 通知或投递最近更新时间。
		ScheduledAt: item.GetScheduledAt(), // 0立即发送。
		ExpiresAt:   item.GetExpiresAt(),   // 0永久有效。
	}
}

// recordTexts 保留RPC的多语言内容及顺序，空列表转换为[]，不恢复被省略的正文。
func recordTexts(items []*message.NoticeText) []types.NoticeText {
	result := make([]types.NoticeText, 0, len(items))
	for _, item := range items {
		result = append(result, types.NoticeText{
			LanguageCode: item.GetLanguageCode(), // 原语言编码。
			Text:         item.GetText(),         // 标题或正文摘要。
		})
	}
	return result
}

// receiverInfos 仅转换消息服务保存的接收快照，名称留给已有分站资料RPC补充。
func receiverInfos(items []*message.NoticeTarget) []types.NoticeReceiverInfo {
	result := make([]types.NoticeReceiverInfo, 0, len(items))
	for _, item := range items {
		result = append(result, types.NoticeReceiverInfo{
			OperatorId:   item.GetOperatorId(),   // 创建时的分站ID。
			OperatorCode: item.GetOperatorCode(), // 创建时的编码，不因改名而变化。
			OperatorName: "",                     // 资料缺失时前端可展示编码。
		})
	}
	return result
}

// senderInfo 按创建人ID复用Core.GetUserById；不冒用查询者身份，也不保存姓名快照。
func (l *ListNoticesLogic) senderInfo(ctx context.Context, id int64, cache map[int64]types.NoticeSenderInfo) types.NoticeSenderInfo {
	if item, ok := cache[id]; ok {
		return item
	}
	result := types.NoticeSenderInfo{
		Id: id, // 即使账号已删除，仍保留原创建人ID。
	}
	if ctx.Err() != nil {
		return result
	}
	if id == ctxdata.UserIDFromCtx(l.ctx) {
		result.Username = ctxdata.ClaimsFromCtx(l.ctx).Username // 本次Token已核实的当前账号名。
	}
	// 直接调用总站Core补充当前账号名和显示名；不存在或失败只影响辅助名称。
	user, err := l.svcCtx.CoreRpc.GetUserById(ctx, &coreclient.IDReq{
		Id: id, // 原创建人ID，与当前查询者可以不同。
	})
	if err == nil && user.GetId() == id {
		result.Username = user.GetUsername()
		result.DisplayName = user.GetDisplayName()
	} else if err != nil && status.Code(err) != codes.NotFound {
		l.Errorw("补充通知创建人资料失败，保留ID展示", logx.Field("sender_id", id), logx.Field("error", err))
	}
	cache[id] = result // 本页重复创建人只查询一次，失败也不连续重试。
	return result
}

// operatorName 复用分站Get查询预览对象当前名称；核对ID和编码防止错误关联。
func (l *ListNoticesLogic) operatorName(ctx context.Context, receiver *types.NoticeReceiverInfo, cache map[int64]string) string {
	if name, ok := cache[receiver.OperatorId]; ok {
		return name
	}
	if ctx.Err() != nil {
		return ""
	}
	// 直接调用已有platform-operator RPC，不增加分站列表接口或跨服务数据库关联。
	response, err := l.svcCtx.OperatorRpc.Get(ctx, &operatorpb.GetOperatorRequest{
		Id: receiver.OperatorId, // 创建时保存的真实分站ID。
	})
	name := ""
	if err == nil && response.GetOperator().GetId() == receiver.OperatorId &&
		response.GetOperator().GetCode() == receiver.OperatorCode {
		name = response.GetOperator().GetName()
	} else if err != nil && status.Code(err) != codes.NotFound {
		l.Errorw("补充通知接收分站名称失败，保留编码展示",
			logx.Field("operator_id", receiver.OperatorId), logx.Field("error", err))
	}
	cache[receiver.OperatorId] = name // 本页同分站只查询一次，失败不重新尝试。
	return name
}
