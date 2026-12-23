package noticeservicelogic

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/platform-message/pkg/notice"
	"oa.98ent.com/p9/platform-message/rpc/ent"
	entnotice "oa.98ent.com/p9/platform-message/rpc/ent/notice"
	"oa.98ent.com/p9/platform-message/rpc/ent/noticedelivery"
	"oa.98ent.com/p9/platform-message/rpc/ent/predicate"
	"oa.98ent.com/p9/platform-message/rpc/internal/svc"
	"oa.98ent.com/p9/platform-message/rpc/pb/message"
)

type ListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// recordFilter 保存规范化参数；now固定本次过期判断，不在查询中更新状态。
type recordFilter struct {
	page        int64
	size        int64
	searchField string
	keyword     string
	status      int64
	now         time.Time
}

// deliveryGroup 对本页投递按通知和状态分组，更新时间取每组最大值。
type deliveryGroup struct {
	NoticeID  int64     `json:"notice_id"`
	Status    int64     `json:"status"`
	Count     int64     `json:"count"`
	Attempted int64     `json:"attempted"` // 该状态中已开始提交的数量。
	UpdatedAt time.Time `json:"updated_at"`
}

type deliveryTotals struct {
	counts    [6]int64
	attempted int64 // 未结束且已开始提交，过期后仍须核对结果。
	updatedAt time.Time
}

// recordRow 只装载列表所需字段，正文摘要和接收预览在同次SQL内生成。
type recordRow struct {
	ent.Notice
	ContentsTruncated bool            `json:"contents_truncated"` // 原正文是否超过200字。
	ReceiverPreview   json.RawMessage `json:"receiver_preview"`   // 当前通知前5个接收分站。
}

func NewListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListLogic {
	return &ListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// List 使用只读可重复读事务查询总数、本页和统计，不迁移、不修复数据、不重试投递。
func (l *ListLogic) List(in *message.ListNoticesRequest) (*message.ListNoticesResponse, error) {
	// 先核对总站身份和分页筛选；RPC不替代API的接口权限判断。
	if err := platformIdentity(l.ctx); err != nil {
		return nil, err
	}
	filter, err := normalizeRecordFilter(in)
	if err != nil {
		return nil, err
	}
	// 实际开启只读快照事务，避免后台回执变化导致筛选总数与本页状态使用不同版本。
	tx, err := l.svcCtx.DB.BeginTx(l.ctx, &stdsql.TxOptions{
		Isolation: stdsql.LevelRepeatableRead, // 整次列表使用同一数据库快照。
		ReadOnly:  true,                       // 数据库禁止本事务内写入。
	})
	if err != nil {
		return nil, l.listError(err)
	}
	defer tx.Rollback() // 任一步失败释放快照；提交成功后此调用不再产生操作。
	result, err := l.listRecords(tx.Client(), filter)
	if err != nil {
		return nil, l.listError(err)
	}
	if err = tx.Commit(); err != nil { // 结束只读事务，不保存通知、回执或已读记录。
		return nil, l.listError(err)
	}
	return result, nil
}

// normalizeRecordFilter 校验搜索及状态并补分页默认值，不修改调用方请求。
func normalizeRecordFilter(in *message.ListNoticesRequest) (recordFilter, error) {
	filter := recordFilter{
		page:        max(in.GetPage(), 1),               // 页码从1开始。
		size:        in.GetPageSize(),                   // 非正数在下方补20。
		searchField: in.GetSearchField(),                // 标题或正文。
		keyword:     strings.TrimSpace(in.GetKeyword()), // 搜索忽略两端空白。
		status:      in.GetStatus(),                     // 0全部，1待处理，2全成功，3失败。
		now:         time.Now().UTC(),                   // 固定本次过期判断时间。
	}
	if filter.size <= 0 {
		filter.size = 20
	}
	filter.size = min(filter.size, 100)
	if filter.searchField == "" {
		filter.searchField = "title"
	}
	if filter.page > math.MaxInt32/filter.size || filter.status < 0 || filter.status > 3 {
		return filter, status.Error(codes.InvalidArgument, "页码或发送状态无效")
	}
	if filter.searchField != "title" && filter.searchField != "content" {
		return filter, status.Error(codes.InvalidArgument, "search_field须为title或content")
	}
	if in.GetType() != "" && in.GetType() != string(notice.TypeOfficial) {
		return filter, status.Error(codes.InvalidArgument, "当前仅支持查询官方通知")
	}
	if !utf8.ValidString(filter.keyword) || utf8.RuneCountInString(filter.keyword) > 200 ||
		strings.ContainsRune(filter.keyword, 0) {
		return filter, status.Error(codes.InvalidArgument, "搜索关键字须为不超过200字的有效文字")
	}
	return filter, nil
}

// listRecords 先筛选再计数分页，创建时间及ID倒序；有接口权限的总站管理员可查全站记录。
func (l *ListLogic) listRecords(db *ent.Client, filter recordFilter) (*message.ListNoticesResponse, error) {
	query := recordQuery(db, filter) // 这里只构造筛选条件，尚未执行SQL。
	total, err := query.Clone().Count(l.ctx)
	if err != nil {
		return nil, err
	}
	rows, err := l.recordRows(query, filter) // SQL只返回摘要及前5个接收对象，不加载完整正文。
	if err != nil {
		return nil, err
	}
	result := &message.ListNoticesResponse{
		List:  make([]*message.NoticeRecord, 0, len(rows)), // 空页保持空数组。
		Total: int64(total),                                // 筛选后的通知总数。
	}
	// 一次分组查询本页各状态数量及更新时间，不装载全部分站的完整投递记录。
	totals, err := l.pageTotals(db, rows)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		item, err := recordInfo(&row.Notice, totals[row.ID], filter.now)
		if err != nil {
			return nil, err
		}
		item.ContentsTruncated = row.ContentsTruncated // 原文截断标记由数据库计算，摘要不再二次判断。
		if err = json.Unmarshal(row.ReceiverPreview, &item.Receivers.List); err != nil {
			return nil, err
		}
		item.Receivers.HasMore = item.Receivers.Count > int64(len(item.Receivers.List))
		result.List = append(result.List, item)
	}
	return result, nil
}

// recordQuery 的状态条件与响应汇总一致；过期仅影响查询结果，不修改保存的状态。
func recordQuery(db *ent.Client, filter recordFilter) *ent.NoticeQuery {
	query := db.Notice.Query().
		Where(entnotice.TypeEQ(entnotice.TypeOfficial))
	if filter.keyword != "" {
		column := entnotice.FieldTitles
		if filter.searchField == "content" {
			column = entnotice.FieldContents
		}
		query = query.Where(recordTextContains(column, filter.keyword))
	}
	pending := entnotice.Or(
		entnotice.And(
			entnotice.Or(entnotice.ExpiresAtIsNil(), entnotice.ExpiresAtGT(filter.now)),
			entnotice.HasDeliveriesWith(noticedelivery.StatusIn(0, 1, 2)),
		),
		entnotice.HasDeliveriesWith(noticedelivery.StatusEQ(1)),
		entnotice.HasDeliveriesWith(noticedelivery.StatusIn(0, 2), noticedelivery.AttemptCountGT(0)),
	)
	sent := entnotice.And(
		entnotice.HasDeliveries(),
		entnotice.Not(entnotice.HasDeliveriesWith(noticedelivery.StatusNEQ(3))),
	)
	switch filter.status {
	case 1:
		query = query.Where(pending)
	case 2:
		query = query.Where(sent)
	case 3:
		query = query.Where(entnotice.Not(pending), entnotice.Not(sent))
	}
	return query
}

// recordTextContains 匹配任一语言的完整text；参数绑定防注入，%和_按普通字符处理。
func recordTextContains(column, keyword string) predicate.Notice {
	return func(selector *sql.Selector) {
		selector.Where(sql.P(func(builder *sql.Builder) {
			builder.WriteString("EXISTS (SELECT 1 FROM jsonb_array_elements(").
				Ident(selector.C(column)).
				WriteString(") AS notice_text WHERE strpos(lower(notice_text->>'text'), lower(").
				Arg(keyword).
				WriteString(")) > 0)")
		}))
	}
}

// pageTotals 按通知ID和状态聚合，max更新时间包含重试、成功确认和终止操作。
func (l *ListLogic) pageTotals(db *ent.Client, rows []recordRow) (map[int64]deliveryTotals, error) {
	result := make(map[int64]deliveryTotals, len(rows))
	if len(rows) == 0 {
		return result, nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	var groups []deliveryGroup
	err := db.NoticeDelivery.Query().
		Where(noticedelivery.NoticeIDIn(ids...)).
		GroupBy(noticedelivery.FieldNoticeID, noticedelivery.FieldStatus).
		Aggregate(ent.As(ent.Count(), "count"), ent.As(ent.Max(noticedelivery.FieldUpdatedAt), "updated_at"),
			func(selector *sql.Selector) string {
				return "COUNT(*) FILTER (WHERE " + selector.C(noticedelivery.FieldAttemptCount) + " > 0) AS attempted"
			}).
		Scan(l.ctx, &groups)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		if group.Status < 0 || group.Status >= 6 {
			return nil, errors.New("通知投递状态超出范围")
		}
		item := result[group.NoticeID]
		item.counts[group.Status] = group.Count
		if group.Status == 1 {
			item.attempted += group.Count // 已受理待回执，即使旧记录缺少尝试次数也不能误报失败。
		} else if group.Status == 0 || group.Status == 2 {
			item.attempted += group.Attempted
		}
		if group.UpdatedAt.After(item.updatedAt) {
			item.updatedAt = group.UpdatedAt
		}
		result[group.NoticeID] = item
	}
	return result, nil
}

// recordRows 在数据库截取各语言前200字，接收预览按原分站ID取前5条；不修改原正文。
func (l *ListLogic) recordRows(query *ent.NoticeQuery, filter recordFilter) ([]recordRow, error) {
	var rows []recordRow
	err := query.
		Order(ent.Desc(entnotice.FieldCreatedAt), ent.Desc(entnotice.FieldID)).
		Offset(int((filter.page-1)*filter.size)).
		Limit(int(filter.size)).
		Select(entnotice.FieldID, entnotice.FieldType, entnotice.FieldTitles, entnotice.FieldIsAll,
			entnotice.FieldSenderID, entnotice.FieldCreatedAt, entnotice.FieldUpdatedAt,
			entnotice.FieldScheduledAt, entnotice.FieldExpiresAt).
		Aggregate(recordSummaryColumns()...).
		Scan(l.ctx, &rows)
	return rows, err
}

// recordSummaryColumns 使用固定字段表达式，动态搜索仍由原查询条件绑定参数。
func recordSummaryColumns() []ent.AggregateFunc {
	return []ent.AggregateFunc{
		func(selector *sql.Selector) string {
			return "(SELECT COALESCE(jsonb_agg(jsonb_set(t.value, '{text}', " +
				"to_jsonb(left(t.value->>'text', 200))) ORDER BY t.ordinality), '[]'::jsonb) " +
				"FROM jsonb_array_elements(" + selector.C(entnotice.FieldContents) +
				") WITH ORDINALITY AS t(value, ordinality)) AS contents"
		},
		func(selector *sql.Selector) string {
			return "EXISTS (SELECT 1 FROM jsonb_array_elements(" + selector.C(entnotice.FieldContents) +
				") AS t(value) WHERE char_length(t.value->>'text') > 200) AS contents_truncated"
		},
		func(selector *sql.Selector) string {
			return "(SELECT COALESCE(jsonb_agg(jsonb_build_object('operator_id', p.operator_id, " +
				"'operator_code', p.operator_code) ORDER BY p.operator_id), '[]'::jsonb) FROM " +
				"(SELECT operator_id, operator_code FROM notice_delivery WHERE notice_id = " +
				selector.C(entnotice.FieldID) + " ORDER BY operator_id LIMIT 5) AS p) AS receiver_preview"
		},
	}
}

// recordInfo 只转换保存的内容和聚合结果；不触发投递、配置修复或已读写入。
func recordInfo(row *ent.Notice, totals deliveryTotals, now time.Time) (*message.NoticeRecord, error) {
	titles, _, err := recordTexts(row.Titles, 200)
	if err != nil {
		return nil, err
	}
	contents, truncated, err := recordTexts(row.Contents, 200)
	if err != nil {
		return nil, err
	}
	expired := row.ExpiresAt != nil && !row.ExpiresAt.After(now)
	delivery := summarizeDelivery(totals, expired)
	updated := row.UpdatedAt // 创建更新时间为下限，取最近一次投递操作时间。
	if totals.updatedAt.After(updated) {
		updated = totals.updatedAt
	}
	return &message.NoticeRecord{
		Id:                row.ID,           // 总站通知ID。
		Type:              string(row.Type), // 当前官方通知。
		Titles:            titles,           // 完整标题，原创建上限200字。
		Contents:          contents,         // 各语言前200字摘要。
		ContentsTruncated: truncated,        // 是否截断过正文。
		Receivers: &message.NoticeReceiverSummary{
			IsAll: row.IsAll,                                                         // 创建时的全部选项。
			Count: delivery.PendingCount + delivery.SentCount + delivery.FailedCount, // 全量接收数量。
			List:  make([]*message.NoticeTarget, 0),                                  // 下方查询预览。
		},
		Delivery:    delivery,                        // 全量投递结果统计。
		Status:      recordStatus(delivery),          // 与筛选条件使用相同优先级。
		SenderId:    row.SenderID,                    // 创建人，不是查询者。
		CreatedAt:   row.CreatedAt.UnixMilli(),       // 创建Unix毫秒。
		UpdatedAt:   updated.UnixMilli(),             // 最近操作Unix毫秒。
		ScheduledAt: optionalMillis(row.ScheduledAt), // 0立即发送。
		ExpiresAt:   optionalMillis(row.ExpiresAt),   // 0永久。
	}, nil
}

// summarizeDelivery 汇总待处理、成功和失败；已提交但结果未知的过期通知仍保留待确认。
func summarizeDelivery(totals deliveryTotals, expired bool) *message.NoticeDeliverySummary {
	result := &message.NoticeDeliverySummary{
		SentCount:    totals.counts[3],                    // 确认分站已保存。
		FailedCount:  totals.counts[4] + totals.counts[5], // 已终止失败及已记录过期。
		ExpiredCount: totals.counts[5],                    // 已记录过期数量。
	}
	pending := totals.counts[0] + totals.counts[1] + totals.counts[2]
	if expired {
		result.PendingCount = totals.attempted // 已尝试或待回执，不能根据有效期推断分站未保存。
		result.FailedCount += pending - totals.attempted
		result.ExpiredCount += pending - totals.attempted // 只有未提交过的过期记录计入失败。
	} else {
		result.PendingCount = pending
	}
	return result
}

// recordStatus 有待处理优先返回1，全成功返回2；失败或异常零接收返回3。
func recordStatus(summary *message.NoticeDeliverySummary) int64 {
	if summary.PendingCount > 0 {
		return 1
	}
	if summary.SentCount > 0 && summary.FailedCount == 0 {
		return 2
	}
	return 3
}

// recordTexts 解码保存的多语言文字并生成Unicode摘要，不修改数据库中的完整正文。
func recordTexts(raw json.RawMessage, limit int) ([]*message.NoticeText, bool, error) {
	var texts []notice.LocalizedText
	if err := json.Unmarshal(raw, &texts); err != nil || len(texts) == 0 {
		return nil, false, errors.New("已保存通知文字格式无效")
	}
	result := make([]*message.NoticeText, 0, len(texts))
	truncated := false
	for _, text := range texts {
		runes := []rune(text.Text) // 按Unicode字符截断，避免中文被按字节切坏。
		if len(runes) > limit {
			runes = runes[:limit]
			truncated = true
		}
		result = append(result, &message.NoticeText{
			LanguageCode: text.LanguageCode, // 原语言编码。
			Text:         string(runes),     // 列表摘要，不覆盖保存的原文。
		})
	}
	return result, truncated, nil
}

// optionalMillis 将可空时间转为Unix毫秒，NULL按接口约定返回0。
func optionalMillis(value *time.Time) int64 {
	if value == nil {
		return 0
	}
	return value.UnixMilli()
}

// listError 在RPC出口记录未知查询故障，对外不返回SQL和连接细节。
func (l *ListLogic) listError(err error) error {
	if l.ctx.Err() != nil {
		return status.FromContextError(l.ctx.Err()).Err()
	}
	l.Errorw("查询总站通知发送记录失败", logx.Field("error", err))
	return status.Error(codes.Internal, "查询通知失败，请稍后重试")
}
