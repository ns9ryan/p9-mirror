package inboxservicelogic

import (
	"context"
	"math"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/noticeread"
	"oa.98ent.com/p9/operator-message/rpc/ent/operatornotice"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/inboxpb"
)

type ListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListLogic {
	return &ListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 分页查询本站未过期通知，不写库。
func (l *ListLogic) List(in *inboxpb.ListNoticesRequest) (*inboxpb.ListNoticesResponse, error) {
	// 从API传入的认证上下文读取分站和管理员，不能由分页请求覆盖身份。
	claims, err := inboxIdentity(l.ctx)
	if err != nil {
		return nil, err
	}
	page := max(in.GetPage(), 1) // 非正页码按第1页查询，返回默认值不写入数据库。
	size := in.GetPageSize()
	if size <= 0 {
		size = 20
	}
	size = min(size, 100) // 每页最多100条，防止单次查询加载过多通知。
	if page > math.MaxInt32/size {
		return nil, status.Error(codes.InvalidArgument, "页码超出范围")
	}
	// 先取本站有效总数，再按接收时间及ID倒序分页，不生成阅读记录。
	now := time.Now().UTC() // 本次总数和分页共用有效期判断时间。
	total, err := visibleNotices(l.svcCtx.DB, claims, now).Count(l.ctx)
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	// 复用本站有效通知条件实际查询本页，稳定倒序；不加载其他分站记录。
	rows, err := visibleNotices(l.svcCtx.DB, claims, now).
		Order(ent.Desc(operatornotice.FieldReceivedAt), ent.Desc(operatornotice.FieldID)).
		Offset(int((page - 1) * size)).
		Limit(int(size)).
		All(l.ctx)
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	result := &inboxpb.ListNoticesResponse{
		List:  make([]*inboxpb.NoticeInfo, 0, len(rows)), // 空页返回空数组。
		Total: int64(total),                              // 当前分站有效总数。
	}
	// 仅查当前管理员对本页通知的已读记录，再与通知合并，不生成缺失的阅读记录。
	reads, err := l.pageReads(claims.OperatorCode, claims.UserID, rows)
	if err != nil {
		return nil, inboxError(l.Logger, err)
	}
	for _, row := range rows {
		// 个人记录的阅读时间有值才映射为已读；false表示列表省略正文。
		item, convertErr := noticeInfo(row, reads[row.ID], false)
		if convertErr != nil {
			return nil, inboxError(l.Logger, convertErr)
		}
		result.List = append(result.List, item)
	}
	return result, nil
}

// pageReads 仅批量读取本页管理员的阅读记录，避免每条通知单独查库。
func (l *ListLogic) pageReads(operator string, userID int64, rows []*ent.OperatorNotice) (map[int64]*ent.NoticeRead, error) {
	result := make(map[int64]*ent.NoticeRead)
	if len(rows) == 0 {
		return result, nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	// 按分站、管理员和本页通知ID一次读取已读表，避免逐条查库。
	reads, err := l.svcCtx.DB.NoticeRead.Query().
		Where(noticeread.OperatorCodeEQ(operator), noticeread.UserIDEQ(userID), noticeread.NoticeIDIn(ids...)).
		All(l.ctx)
	for _, row := range reads {
		result[row.NoticeID] = row
	}
	return result, err
}
