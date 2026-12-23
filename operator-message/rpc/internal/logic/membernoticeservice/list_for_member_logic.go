package membernoticeservicelogic

import (
	"context"
	"math"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernoticereceiver"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

// ListForMemberLogic 只读查询后端指定会员的有效收件，不负责登录认证。
type ListForMemberLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewListForMemberLogic 创建会员收件查询逻辑，日志关联当前RPC请求。
func NewListForMemberLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListForMemberLogic {
	return &ListForMemberLogic{
		ctx:    ctx,                   // 当前查询请求。
		svcCtx: svcCtx,                // 复用本服务数据库。
		Logger: logx.WithContext(ctx), // 查询失败记录到当前请求。
	}
}

// ListForMember 分页展示已到发送时间的个人收件，不依赖Broker确认、不标记已读。
func (l *ListForMemberLogic) ListForMember(in *membernoticepb.ListMemberNoticesRequest) (*membernoticepb.ListMemberNoticesResponse, error) {
	if err := validateMemberInbox(in.GetIdentity()); err != nil { // 内部范围校验，不代表验证会员Token。
		return nil, err
	}
	page := max(in.GetPage(), 1) // 非正页码使用第1页。
	size := in.GetPageSize()
	if size <= 0 {
		size = 20 // 未指定时每页20条。
	}
	size = min(size, 100) // 限制单次返回数量及标题主表查询范围。
	if page > math.MaxInt32/size {
		return nil, status.Error(codes.InvalidArgument, "页码超出范围")
	}
	now := time.Now().UTC() // 总数、当前页及标题读取共用发送和有效期判断时间。
	total, err := visibleMemberInbox(l.svcCtx.DB, in.Identity, now).
		Count(l.ctx)
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	// 只取本页通知ID、创建时间和阅读状态，不加载重试错误、租约或通知正文。
	rows, err := visibleMemberInbox(l.svcCtx.DB, in.Identity, now).
		Select(membernoticereceiver.FieldID, membernoticereceiver.FieldNoticeID,
			membernoticereceiver.FieldCreatedAt, membernoticereceiver.FieldReadAt).
		Order(ent.Desc(membernoticereceiver.FieldCreatedAt), ent.Desc(membernoticereceiver.FieldID)).
		Offset(int((page - 1) * size)).
		Limit(int(size)).
		All(l.ctx)
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	items, err := l.pageNotices(in.Identity, rows, now) // 批量读取本站本页标题，避免逐条查询。
	if err != nil {
		return nil, memberInboxError(l.Logger, err)
	}
	return &membernoticepb.ListMemberNoticesResponse{
		List:  items,        // 空页保持空数组，列表省略正文。
		Total: int64(total), // 当前会员的有效收件总数。
	}, nil
}

// pageNotices 每页最多一次查询标题主表，按收件分页顺序合并个人状态。
func (l *ListForMemberLogic) pageNotices(identity *membernoticepb.MemberInboxIdentity, rows []*ent.MemberNoticeReceiver, now time.Time) ([]*membernoticepb.MemberNoticeInfo, error) {
	items := make([]*membernoticepb.MemberNoticeInfo, 0, len(rows))
	if len(rows) == 0 {
		return items, nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.NoticeID) // 只加载本页已匹配收件关系的通知。
	}
	// 正文列不在SELECT内；分站和有效期条件与收件子查询相同。
	notices, err := l.svcCtx.DB.MemberNotice.Query().
		Where(membernotice.IDIn(ids...), membernotice.OperatorCodeEQ(identity.OperatorCode), memberNoticeDue(now)).
		Select(membernotice.FieldID, membernotice.FieldTitles, membernotice.FieldCreatedAt,
			membernotice.FieldScheduledAt, membernotice.FieldExpiresAt).
		All(l.ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*ent.MemberNotice, len(notices))
	for _, notice := range notices {
		byID[notice.ID] = notice // 按ID匹配后恢复收件分页顺序，不改变数据库顺序。
	}
	for _, row := range rows {
		notice := byID[row.NoticeID]
		if notice == nil {
			continue // 两次查询之间可能被管理员软删；本页跳过，不恢复正文或报内部错误。
		}
		item, convertErr := memberInboxInfo(notice, row, false) // 列表不加载正文、不改变已读。
		if convertErr != nil {
			return nil, convertErr
		}
		items = append(items, item)
	}
	return items, nil
}
