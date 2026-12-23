package membernoticeservicelogic

import (
	"context"
	stdsql "database/sql"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent/predicate"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

// ListForOperatorLogic 查询本站会员通知的发送记录，不负责创建通知或投递提醒。
type ListForOperatorLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// memberRecordFilter 保存当前查询副本和固定时刻，不改变调用方参数或数据库状态。
type memberRecordFilter struct {
	page     int64                                          // 从1开始的页码。
	size     int64                                          // 每页1～100条。
	operator string                                         // Core核实的分站编码。
	request  *membernoticepb.ListMemberNoticeRecordsRequest // 查询副本，不修改原参数。
	now      time.Time                                      // 本次快照共用的UTC过期判断时刻。
}

// memberRecordTotals 一次SQL汇总当前页的接收记录，不加载凭据或完整会员对象。
type memberRecordTotals struct {
	NoticeID  int64 `json:"notice_id"`  // 原通知ID。
	Count     int64 `json:"count"`      // 实际接收关系数。
	Pending   int64 `json:"pending"`    // 等待发布或重试数。
	Acked     int64 `json:"acked"`      // Broker确认数。
	Failed    int64 `json:"failed"`     // 停止重试或过期数。
	ReadCount int64 `json:"read_count"` // 首次阅读有记录的数量。
	Touched   int64 `json:"touched"`    // 已尝试或已有处理结果的数量。
	LastMS    int64 `json:"last_ms"`    // 已知持久化事件的最近Unix毫秒。
}

// memberRecordRow 只接收列表列及数据库生成的摘要，避免装载完整长正文。
type memberRecordRow struct {
	ent.MemberNotice
	ContentsTruncated bool `json:"contents_truncated"` // 任一语言原文超过200字。
}

// NewListForOperatorLogic 关联本次查询的日志和上下文，构造时不执行SQL。
func NewListForOperatorLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListForOperatorLogic {
	return &ListForOperatorLogic{
		ctx:    ctx,                   // 当前请求和认证身份。
		svcCtx: svcCtx,                // 复用消息数据库。
		Logger: logx.WithContext(ctx), // 关联本次查询日志。
	}
}

// ListForOperator 查询认证分站的手动及自动通知记录，接口权限由API检查。
func (l *ListForOperatorLogic) ListForOperator(in *membernoticepb.ListMemberNoticeRecordsRequest) (*membernoticepb.ListMemberNoticeRecordsResponse, error) {
	filter, err := normalizeMemberRecord(l.ctx, in) // 先核对本站管理员，再校验分页和筛选。
	if err != nil {
		return nil, err
	}
	// 真正开启只读快照事务，后台投递变化不影响本次总数、筛选和汇总的一致性。
	tx, err := l.svcCtx.DB.BeginTx(l.ctx, &stdsql.TxOptions{
		Isolation: stdsql.LevelRepeatableRead, // 整次列表使用同一快照。
		ReadOnly:  true,                       // 禁止本事务内业务写入。
	})
	if err != nil {
		return nil, recordError(l.Logger, err)
	}
	defer tx.Rollback() // 任一步失败释放快照；提交后此调用不再产生操作。
	// 将同一只读事务的客户端传给列表和统计查询，任一步失败都由上面的defer释放事务。
	result, err := l.listRecords(tx.Client(), filter)
	if err != nil {
		return nil, recordError(l.Logger, err)
	}
	if err = tx.Commit(); err != nil { // 只结束快照，不保存通知、投递或已读状态。
		return nil, recordError(l.Logger, err)
	}
	return result, nil
}

// listRecords 先按本站条件筛选分页，再一次聚合本页接收关系，包含未来定时和过期记录。
func (l *ListForOperatorLogic) listRecords(db *ent.Client, filter memberRecordFilter) (*membernoticepb.ListMemberNoticeRecordsResponse, error) {
	query := memberRecordQuery(db, filter)   // 只构造条件，尚未执行SQL。
	total, err := query.Clone().Count(l.ctx) // 实际查询筛选后的总数，此时尚未应用分页。
	if err != nil {
		return nil, err
	}
	var summaries []memberRecordRow
	// 只查询当前页所需字段；正文摘要在数据库内生成，不把完整长正文加载到服务内存。
	err = query.
		Order(ent.Desc(membernotice.FieldCreatedAt), ent.Desc(membernotice.FieldID)). // 创建时间倒序，同毫秒按ID倒序。
		Offset(int((filter.page-1)*filter.size)).                                     // 页码从1开始，跳过前面各页。
		Limit(int(filter.size)).                                                      // 本页最多返回校验后的条数，上限100。
		Select(membernotice.FieldID, membernotice.FieldRequestNo, membernotice.FieldTitles,
			membernotice.FieldReceiverCount, membernotice.FieldSenderID, membernotice.FieldCreatedAt,
			membernotice.FieldScheduledAt, membernotice.FieldExpiresAt,
							membernotice.FieldSourceCode, membernotice.FieldEventNo, membernotice.FieldEventType). // 包含自动事件来源及编号。
		Aggregate(memberSummaryColumns()...). // 附加多语言正文摘要和是否截断标记。
		Scan(l.ctx, &summaries)               // 实际执行分页SQL，结果写入本地列表副本。
	if err != nil {
		return nil, err
	}
	rows := make([]*ent.MemberNotice, 0, len(summaries))
	for index := range summaries {
		rows = append(rows, &summaries[index].MemberNotice) // 只给共用统计传递本页通知，未装载原正文。
	}
	totals, err := recordTotals(l.ctx, db, rows, filter) // 共用查询按通知汇总待发送、确认、失败和已读数量。
	if err != nil {
		return nil, err
	}
	result := &membernoticepb.ListMemberNoticeRecordsResponse{
		List:  make([]*membernoticepb.MemberNoticeRecord, 0, len(rows)), // 空页返回[]。
		Total: int64(total),                                             // 符合筛选的全量通知数。
	}
	for index, row := range rows {
		item, err := memberRecordInfo(row, totals[row.ID], filter.now) // 转换多语言内容、汇总状态及时间，不触发发送。
		if err != nil {
			return nil, err
		}
		item.ContentsTruncated = summaries[index].ContentsTruncated // 原文长度由数据库判断，详情不使用此摘要。
		result.List = append(result.List, item)                     // 保留数据库分页顺序，不改变通知或会员个人状态。
	}
	return result, nil
}

// memberSummaryColumns 截取各语言前200字并计算标记，完整正文仍保存在PG且用于原文搜索。
func memberSummaryColumns() []ent.AggregateFunc {
	return []ent.AggregateFunc{
		func(selector *sql.Selector) string {
			// 展开正文语言数组，仅替换每项text为前200字，再按原数组顺序聚合；空数组仍返回[]。
			return "(SELECT COALESCE(jsonb_agg(jsonb_set(t.value, '{text}', " +
				"to_jsonb(left(t.value->>'text', 200))) ORDER BY t.ordinality), '[]'::jsonb) " +
				"FROM jsonb_array_elements(" + selector.C(membernotice.FieldContents) +
				") WITH ORDINALITY AS t(value, ordinality)) AS contents"
		},
		func(selector *sql.Selector) string {
			// 任一语言正文超过200字即标记截断，供前端决定是否通过详情接口读取完整内容。
			return "EXISTS (SELECT 1 FROM jsonb_array_elements(" + selector.C(membernotice.FieldContents) +
				") AS t(value) WHERE char_length(t.value->>'text') > 200) AS contents_truncated"
		},
	}
}

// memberRecordQuery 组合本站、原文、语言、时间及状态条件，先筛选后分页。
func memberRecordQuery(db *ent.Client, filter memberRecordFilter) *ent.MemberNoticeQuery {
	// 分站取自已核实的管理员身份；时间条件由共用构造函数生成，此处尚未查询数据库。
	query := db.MemberNotice.Query().
		Where(membernotice.OperatorCodeEQ(filter.operator), membernotice.DeletedAtIsNil(), memberRecordTime(filter))
	if filter.request.Keyword != "" {
		column := membernotice.FieldTitles // 默认搜索标题，各语言任一项匹配即可。
		if filter.request.SearchField == "content" {
			column = membernotice.FieldContents // 正文搜索使用数据库原文，不使用列表200字摘要。
		}
		// 复用多语言文字条件，将关键词作为SQL绑定参数，不直接拼接用户输入。
		query = query.Where(memberRecordText(column, "text", filter.request.Keyword))
	}
	if filter.request.LanguageCode != "" {
		// 仅要求原通知包含该语言；与上面的任意语言关键词匹配分别判断，不裁剪返回语言。
		query = query.Where(memberRecordText(membernotice.FieldTitles, "language_code", filter.request.LanguageCode))
	}
	if filter.request.Status > 0 {
		// 0不筛选；正数按各会员接收关系汇总出的通知状态筛选，而不是按个人已读状态筛选。
		query = query.Where(memberRecordState(filter))
	}
	return query
}

// memberRecordText 搜索任一语言完整text，%和_按普通文字；语言编码按原值精确匹配。
func memberRecordText(column, field, value string) predicate.MemberNotice {
	return func(selector *sql.Selector) {
		// 构造EXISTS条件，语言数组中任意一项匹配即可；column和field仅由本文件固定调用提供。
		selector.Where(sql.P(func(builder *sql.Builder) {
			builder.WriteString("EXISTS (SELECT 1 FROM jsonb_array_elements(").
				Ident(selector.C(column)).
				WriteString(") AS notice_text WHERE ")
			if field == "language_code" {
				builder.WriteString("notice_text->>'language_code' = ").
					Arg(value) // 语言编码按原值精确匹配，不转换大小写。
			} else {
				// 使用忽略大小写的子串查找，不使用LIKE，关键词中的%和_不作为通配符。
				builder.WriteString("strpos(lower(notice_text->>'text'), lower(").
					Arg(value). // 绑定原关键词，避免用户文字被解释为SQL。
					WriteString(")) > 0")
			}
			builder.WriteString(")")
		}))
	}
}

// memberRecordTime 按创建或计划时间筛选；立即发送用创建时间，不作为实际会员接收时间。
func memberRecordTime(filter memberRecordFilter) predicate.MemberNotice {
	return func(selector *sql.Selector) {
		selector.Where(sql.P(func(builder *sql.Builder) {
			builder.WriteString("TRUE") // 未传起止时间时不限制。
			if filter.request.CreatedFrom > 0 {
				builder.WriteString(" AND ")
				// 追加所选创建或计划时间表达式，与起点进行包含边界的比较。
				writeMemberRecordTime(builder, selector, filter.request.TimeField)
				builder.WriteString(" >= ").
					Arg(time.UnixMilli(filter.request.CreatedFrom).UTC()) // 起点Unix毫秒转UTC，使用绑定参数。
			}
			if filter.request.CreatedTo > 0 {
				builder.WriteString(" AND ")
				// 终点使用同一种时间字段，0不添加上限；这里只生成条件，不执行查询。
				writeMemberRecordTime(builder, selector, filter.request.TimeField)
				builder.WriteString(" <= ").
					Arg(time.UnixMilli(filter.request.CreatedTo).UTC()) // 终点Unix毫秒转UTC，包含边界。
			}
		}))
	}
}

// writeMemberRecordTime 仅从固定字段取时间，不将请求字段名拼接成SQL。
func writeMemberRecordTime(builder *sql.Builder, selector *sql.Selector, field string) {
	if field == "send_at" {
		builder.WriteString("COALESCE(").
			Ident(selector.C(membernotice.FieldScheduledAt)). // 定时通知取计划发送时间。
			WriteString(", ").
			Ident(selector.C(membernotice.FieldCreatedAt)). // 立即通知无计划时间，回退到创建时间。
			WriteString(")")
		return
	}
	builder.Ident(selector.C(membernotice.FieldCreatedAt)) // 默认筛选创建时间，不代表实际发布或接收时间。
}

// memberRecordState 关联接收记录与正文站点，过期未确认归为失败，判定与响应汇总一致。
func memberRecordState(filter memberRecordFilter) predicate.MemberNotice {
	return func(selector *sql.Selector) {
		selector.Where(sql.P(func(builder *sql.Builder) {
			// 没有过期时间或过期时间晚于本次查询时刻，且仍有状态0的接收关系，视为尚有待处理任务。
			builder.WriteString("(SELECT CASE WHEN (").
				Ident(selector.C(membernotice.FieldExpiresAt)).
				WriteString(" IS NULL OR ").
				Ident(selector.C(membernotice.FieldExpiresAt)).
				WriteString(" > ").
				Arg(filter.now) // 使用本次固定UTC时刻，避免各条统计的过期判断时刻不同。
			builder.WriteString(") AND COUNT(*) FILTER (WHERE r.status = 0) > 0 THEN ")
			// 尚有待处理时：全部未尝试为1待发送；已有尝试或处理结果为2发送中。
			builder.WriteString("CASE WHEN COUNT(*) FILTER (WHERE r.status <> 0 OR r.attempt_count > 0) = 0 ")
			builder.WriteString("THEN 1 ELSE 2 END ELSE CASE WHEN COUNT(*) > 0 AND COUNT(*) = ")
			// 没有待处理时：原接收关系齐全且全部状态1为3已发送；其他为4失败，不表示会员已读。
			builder.Ident(selector.C(membernotice.FieldReceiverCount)).
				WriteString(" AND COUNT(*) FILTER (WHERE r.status <> 1) = 0 THEN 3 ELSE 4 END END ")
			// 按通知ID及分站同时关联接收记录，避免混入其他分站；仅计算查询状态，不写回数据库。
			builder.WriteString("FROM member_notice_receiver AS r WHERE r.notice_id = ").
				Ident(selector.C(membernotice.FieldID)).
				WriteString(" AND r.operator_code = ").
				Ident(selector.C(membernotice.FieldOperatorCode)).
				WriteString(") = ").
				Arg(filter.request.Status) // 与请求指定的1～4汇总状态比较，0已在调用处跳过。
		}))
	}
}
