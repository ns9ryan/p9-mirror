package membernoticeservicelogic

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-message/pkg/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent"
	entnotice "oa.98ent.com/p9/operator-message/rpc/ent/membernotice"
	"oa.98ent.com/p9/operator-message/rpc/ent/membernoticereceiver"
	"oa.98ent.com/p9/operator-message/rpc/ent/predicate"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

// memberNoticeOrigin 保存已经校验的自动事件身份；手动通知仍从原管理员上下文取得身份。
type memberNoticeOrigin struct {
	operator  string  // 已授权接收分站。
	senderID  int64   // 自动业务为0，手动通知必须保留原管理员ID。
	source    string  // 独立业务来源，手动为空。
	eventNo   *string // 自动事件编号，手动为NULL。
	eventType string  // 固定模板编码，手动为空。
}

// operatorRecordIdentity 核对API传递的本站管理员身份；接口权限仍由API向Core检查。
func operatorRecordIdentity(ctx context.Context) (*ctxdata.Claims, error) {
	claims := ctxdata.ClaimsFromCtx(ctx)
	if claims == nil || claims.UserID <= 0 || !claims.UserType.IsOperator() || claims.IsPlatform ||
		claims.OperatorCode == "" || !claims.TokenType.IsAccess() {
		return nil, status.Error(codes.Unauthenticated, "需要本站管理员访问身份")
	}
	return claims, nil
}

// createInput 两个创建操作共用身份和参数校验，不在RPC里调用CRM或Core。
func createInput(ctx context.Context, in *membernoticepb.CreateMemberNoticeRequest) (*membernotice.CreateRequest, string, error) {
	if _, err := operatorRecordIdentity(ctx); err != nil { // 创建和管理查询共用本站管理员身份校验。
		return nil, "", err
	}
	if in == nil {
		return nil, "", status.Error(codes.InvalidArgument, "通知不能为空")
	}
	request := membernotice.CreateRequest{
		RequestNo:   in.RequestNo,   // 创建请求编号，身份不参与前端请求。
		MemberIDs:   in.MemberIds,   // API核实的本站会员ID。
		ScheduledAt: in.ScheduledAt, // 计划Unix毫秒，0立即。
		ExpiresAt:   in.ExpiresAt,   // 有效期Unix毫秒，0永久。
	}
	for _, text := range in.Titles {
		request.Titles = append(request.Titles, membernotice.Text{
			LanguageCode: text.GetLanguageCode(), // nil项映射为空，交共享校验拒绝。
			Text:         text.GetText(),         // 保留标题原文。
		})
	}
	for _, text := range in.Contents {
		request.Contents = append(request.Contents, membernotice.Text{
			LanguageCode: text.GetLanguageCode(), // 正文语言编码。
			Text:         text.GetText(),         // 保留正文原文。
		})
	}
	prepared, hash, err := membernotice.Prepare(request) // 复制、排序并计算规范化摘要，不写入数据库。
	if err != nil {
		return nil, "", status.Error(codes.InvalidArgument, err.Error())
	}
	return prepared, hash, nil
}

// existingCreate 按分站、管理员、请求编号查重，包含管理员已删除记录，防止重试恢复已撤下通知。
func existingCreate(ctx context.Context, db *ent.Client, request *membernotice.CreateRequest, hash string) (*membernoticepb.CreateMemberNoticeResponse, error) {
	claims := ctxdata.ClaimsFromCtx(ctx)
	row, err := db.MemberNotice.Query().
		Where(entnotice.OperatorCodeEQ(claims.OperatorCode), entnotice.SenderIDEQ(claims.UserID),
			entnotice.RequestNoEQ(request.RequestNo)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.RequestHash != hash {
		return nil, status.Error(codes.AlreadyExists, "请求编号已使用，请勿更改原请求内容")
	}
	return &membernoticepb.CreateMemberNoticeResponse{
		MessageId:     row.ID,                   // 原始通知ID。
		ReceiverCount: int64(row.ReceiverCount), // 原接收会员总数，不重新计算发送状态。
		IsDuplicate:   true,                     // 没有重复写入正文或关系。
	}, nil
}

// createError 保留参数、编号冲突和取消语义，未知数据库错误不暴露给前端。
func createError(logger logx.Logger, err error) error {
	if err == nil || status.Code(err) == codes.AlreadyExists || status.Code(err) == codes.InvalidArgument {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	logger.Errorw("创建或检查会员通知失败", logx.Field("error", err))
	return status.Error(codes.Internal, "会员通知暂时无法保存，请稍后重试")
}

// validateMemberInbox 只验证后端提供的查询范围，不检查Token，也不将参数视为已登录证明。
func validateMemberInbox(identity *membernoticepb.MemberInboxIdentity) error {
	if identity == nil || identity.MemberId <= 0 {
		return status.Error(codes.InvalidArgument, "会员ID须为正整数")
	}
	if identity.OperatorCode == "" || len(identity.OperatorCode) > 64 ||
		strings.TrimSpace(identity.OperatorCode) != identity.OperatorCode {
		return status.Error(codes.InvalidArgument, "分站编码不能为空、带首尾空白或超过64字节")
	}
	return nil
}

// saveCreate 同一事务保存一份正文和全部会员关系，提交前任一步失败均回滚。
func (l *CreateLogic) saveCreate(request *membernotice.CreateRequest, hash string, now time.Time) (*membernoticepb.CreateMemberNoticeResponse, error) {
	tx, err := l.svcCtx.DB.Tx(l.ctx) // 此处真正开启事务，后续只能通过tx写入。
	if err != nil {
		return nil, err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, stdsql.ErrTxDone) {
			l.Errorw("回滚会员通知事务失败", logx.Field("error", rollbackErr))
		}
	}()
	row, err := l.insertNotice(tx, request, hash, now) // 正文先写事务，此时尚未提交。
	if err != nil {
		return nil, err
	}
	if err = l.insertReceivers(tx, row.ID, request, now); err != nil { // 各批接收人仍共用当前事务。
		return nil, err
	}
	if err = tx.Commit(); err != nil { // 全部批次提交成功，才向API返回已保存结果。
		return nil, err
	}
	return &membernoticepb.CreateMemberNoticeResponse{
		MessageId:     row.ID,                        // 已提交的会员通知ID。
		ReceiverCount: int64(len(request.MemberIDs)), // 完整接收人数，不是MQTT发送数。
		IsDuplicate:   false,                         // 本次新建。
	}, nil
}

// insertNotice 通过事务客户端保存本站一份多语言正文和创建信息。
func (l *CreateLogic) insertNotice(tx *ent.Tx, request *membernotice.CreateRequest, hash string, now time.Time) (*ent.MemberNotice, error) {
	titles, err := json.Marshal(request.Titles) // 标题保留原文和语言，规范化顺序已在输入校验完成。
	if err != nil {
		return nil, err
	}
	contents, err := json.Marshal(request.Contents) // 正文不按接收会员重复保存。
	if err != nil {
		return nil, err
	}
	origin := l.origin
	if origin == nil {
		claims := ctxdata.ClaimsFromCtx(l.ctx) // 手动请求继续使用Core已核实的管理员身份。
		origin = &memberNoticeOrigin{
			operator: claims.OperatorCode, // 原管理员所属分站。
			senderID: claims.UserID,       // 原管理员ID，不修改手动通知语义。
		}
	}
	return tx.MemberNotice.Create().
		SetOperatorCode(origin.operator).                          // 已认证的分站范围。
		SetSenderID(origin.senderID).                              // 自动业务为0，不冒用管理员。
		SetSourceCode(origin.source).                              // 手动为空，自动为业务凭据来源。
		SetNillableEventNo(origin.eventNo).                        // 手动为NULL，不影响旧请求索引。
		SetEventType(origin.eventType).                            // 自动事件模板编码，手动为空。
		SetRequestNo(request.RequestNo).                           // 原请求编号。
		SetRequestHash(hash).                                      // 同编号重试的内容摘要。
		SetReceiverCount(len(request.MemberIDs)).                  // 原接收范围数量。
		SetTitles(titles).                                         // 多语言标题。
		SetContents(contents).                                     // 多语言正文。
		SetNillableScheduledAt(nullableTime(request.ScheduledAt)). // 0保存NULL表示立即。
		SetNillableExpiresAt(nullableTime(request.ExpiresAt)).     // 0保存NULL表示不过期。
		SetCreatedAt(now).                                         // 与关系表使用同一创建时间。
		Save(l.ctx)
}

// insertReceivers 每批200名会员，所有批次仍在同一事务中；状态0交独立后台到期处理。
func (l *CreateLogic) insertReceivers(tx *ent.Tx, noticeID int64, request *membernotice.CreateRequest, now time.Time) error {
	due := now                                     // 立即通知从创建时间起可处理，只有事务提交后后台才能读到接收关系。
	operator := ctxdata.OperatorCodeFromCtx(l.ctx) // 原手动通知分站来自管理员上下文。
	if l.origin != nil {
		operator = l.origin.operator // 自动通知只取已验证的业务来源授权分站。
	}
	if request.ScheduledAt > 0 {
		due = time.UnixMilli(request.ScheduledAt).UTC() // 保留前端选择的毫秒计划时间。
	}
	for batch := range slices.Chunk(request.MemberIDs, 200) {
		builders := make([]*ent.MemberNoticeReceiverCreate, 0, len(batch))
		for _, id := range batch {
			builders = append(builders, tx.MemberNoticeReceiver.Create().
				SetOperatorCode(operator). // 与正文同分站。
				SetNoticeID(noticeID).     // 关联本事务创建的正文。
				SetMemberID(id).           // 手动由API核实，自动由已认证业务方保证本站会员归属。
				SetStatus(0).              // 仅待处理，不能宣告会员已收到。
				SetNextAttemptAt(due).     // 首次允许处理时间。
				SetCreatedAt(now))         // 与正文同时提交，不预写已读或清空。
		}
		if err := tx.MemberNoticeReceiver.CreateBulk(builders...).
			Exec(l.ctx); err != nil { // 执行本批INSERT还不等于提交，失败由外层统一回滚。
			return err
		}
	}
	return nil
}

// nullableTime 将接口毫秒转为UTC数据库时间，0保持NULL。
func nullableTime(value int64) *time.Time {
	if value == 0 {
		return nil
	}
	result := time.UnixMilli(value).UTC() // 毫秒精度与Schema对应。
	return &result
}

// memberNoticeDue 构造未被管理员删除的正文可见条件；计划含边界，过期不含边界，不按MQTT状态过滤。
func memberNoticeDue(now time.Time) predicate.MemberNotice {
	return entnotice.And(
		entnotice.DeletedAtIsNil(), // 管理员删除后所有会员均不可查询、已读或清空该正文。
		entnotice.Or(entnotice.ScheduledAtIsNil(), entnotice.ScheduledAtLTE(now)),
		entnotice.Or(entnotice.ExpiresAtIsNil(), entnotice.ExpiresAtGT(now)),
	)
}

// visibleMemberInbox 构造当前分站及会员未清空的有效收件查询，仅生成条件、不执行SQL。
func visibleMemberInbox(db *ent.Client, identity *membernoticepb.MemberInboxIdentity, now time.Time) *ent.MemberNoticeReceiverQuery {
	return db.MemberNoticeReceiver.Query().
		Where(memberInboxFilter(identity, now))
}

// memberInboxFilter 查询和状态更新共用分站、会员、删除及有效期条件，不按提醒状态判断已读。
func memberInboxFilter(identity *membernoticepb.MemberInboxIdentity, now time.Time) predicate.MemberNoticeReceiver {
	return membernoticereceiver.And(
		membernoticereceiver.OperatorCodeEQ(identity.OperatorCode),
		membernoticereceiver.MemberIDEQ(identity.MemberId),
		membernoticereceiver.DeletedAtIsNil(),
		func(selector *sql.Selector) {
			notice := sql.Table(entnotice.Table)
			// 关联匹配通知ID与分站，避免错误关系指向其他分站正文；随外层查询一次执行。
			available := sql.Select(notice.C(entnotice.FieldID)).
				From(notice).
				Where(sql.And(
					sql.ColumnsEQ(notice.C(entnotice.FieldID), selector.C(membernoticereceiver.FieldNoticeID)),
					sql.ColumnsEQ(notice.C(entnotice.FieldOperatorCode), selector.C(membernoticereceiver.FieldOperatorCode)),
				))
			memberNoticeDue(now)(available) // 复用正文时间条件，不提前展示定时通知。
			selector.Where(sql.Exists(available))
		})
}

// memberInboxInfo 转换本会员收件，详情才解码正文；不回写已读、提醒状态或通知内容。
func memberInboxInfo(notice *ent.MemberNotice, receiver *ent.MemberNoticeReceiver, detail bool) (*membernoticepb.MemberNoticeInfo, error) {
	if notice == nil {
		return nil, errors.New("会员收件查询期间正文缺失")
	}
	item := &membernoticepb.MemberNoticeInfo{
		Id:        notice.ID,                             // 与MQTT的notice_id一致，不使用关系表ID。
		Titles:    make([]*membernoticepb.NoticeText, 0), // 多语言标题，空数组不返回null。
		Contents:  make([]*membernoticepb.NoticeText, 0), // 列表不加载正文，详情才填充。
		CreatedAt: notice.CreatedAt.UnixMilli(),          // 创建时刻，Unix毫秒。
	}
	if err := json.Unmarshal(notice.Titles, &item.Titles); err != nil { // 解码原多语言标题，不改变语言。
		return nil, err
	}
	if detail {
		if err := json.Unmarshal(notice.Contents, &item.Contents); err != nil { // 详情保留全部语言原正文。
			return nil, err
		}
	}
	if notice.ScheduledAt != nil {
		item.ScheduledAt = notice.ScheduledAt.UnixMilli() // NULL保留0，表示立即发送。
	}
	if notice.ExpiresAt != nil {
		item.ExpiresAt = notice.ExpiresAt.UnixMilli() // NULL保留0，表示不过期。
	}
	if receiver.ReadAt != nil {
		item.IsRead = true                        // 当前会员是否已读，与Broker确认无关。
		item.ReadAt = receiver.ReadAt.UnixMilli() // 首次阅读Unix毫秒，未读保留0。
	}
	return item, nil
}

// memberInboxError 保留取消、超时及不存在语义，未知数据库或解码错误仅在后端日志记录。
func memberInboxError(logger logx.Logger, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	if ent.IsNotFound(err) {
		return status.Error(codes.NotFound, "通知不存在或当前不可查看")
	}
	logger.Errorw("处理会员收件或个人状态失败", logx.Field("error", err))
	return status.Error(codes.Internal, "会员通知暂时无法处理，请稍后重试")
}

// changeMemberInbox 原子更新该会员当前有效收件；使用语句快照，不逐条读取或开启跨批次事务。
func changeMemberInbox(ctx context.Context, db *ent.Client, identity *membernoticepb.MemberInboxIdentity, clear bool) (int64, error) {
	now := time.Now().UTC().Truncate(time.Millisecond) // 本次发送、过期判断和个人操作时间共用UTC毫秒。
	update := db.MemberNoticeReceiver.Update().
		Where(memberInboxFilter(identity, now)) // 仅构造更新器，尚未执行SQL。
	if clear {
		update.SetDeletedAt(now) // 未读直接清空只写删除时间，保留read_at原值。
	} else {
		update.Where(membernoticereceiver.ReadAtIsNil()). // 只补首次阅读，不覆盖已读时间。
									SetReadAt(now) // 将仍未读的可见通知统一标记为本次操作时间。
	}
	// 一条UPDATE原子执行并提交；失败整条回滚，不包含语句开始后新插入的收件或未来通知。
	count, err := update.Save(ctx)
	return int64(count), err // 仅返回实际新增状态的条数，不触碰MQTT重试、租约或确认字段。
}

// recordTotals 一次聚合当前页的提醒和阅读状态，清空不抹去投递与已读历史。
func recordTotals(ctx context.Context, db *ent.Client, rows []*ent.MemberNotice, filter memberRecordFilter) (map[int64]memberRecordTotals, error) {
	result := make(map[int64]memberRecordTotals, len(rows))
	if len(rows) == 0 {
		return result, nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID) // 聚合范围最多为当前100条通知。
	}
	var groups []memberRecordTotals
	err := db.MemberNoticeReceiver.Query().
		Where(membernoticereceiver.OperatorCodeEQ(filter.operator), membernoticereceiver.NoticeIDIn(ids...)).
		GroupBy(membernoticereceiver.FieldNoticeID).
		Aggregate(memberRecordAggregates()...).
		Scan(ctx, &groups)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		result[group.NoticeID] = group // 每条通知一组，过期由正文时间进一步判断。
	}
	return result, nil
}

// memberRecordAggregates 只返回固定SQL表达式，时间转毫秒避免MAX可空时间的扫描差异。
func memberRecordAggregates() []ent.AggregateFunc {
	expressions := []string{
		"COUNT(*) AS count",
		"COUNT(*) FILTER (WHERE status = 0) AS pending",
		"COUNT(*) FILTER (WHERE status = 1) AS acked",
		"COUNT(*) FILTER (WHERE status IN (2, 3)) AS failed",
		"COUNT(*) FILTER (WHERE read_at IS NOT NULL) AS read_count",
		"COUNT(*) FILTER (WHERE attempt_count > 0 OR status <> 0) AS touched",
		"COALESCE(FLOOR(EXTRACT(EPOCH FROM MAX(GREATEST(created_at, broker_acked_at, " +
			"read_at, deleted_at))) * 1000), 0)::bigint AS last_ms",
	}
	result := make([]ent.AggregateFunc, 0, len(expressions))
	for _, expression := range expressions {
		result = append(result, func(*sql.Selector) string { return expression }) // 每项为固定聚合，不读取外部输入。
	}
	return result
}

// memberRecordInfo 解码查询提供的正文或摘要，原文和发送状态均不修改。
func memberRecordInfo(row *ent.MemberNotice, totals memberRecordTotals, now time.Time) (*membernoticepb.MemberNoticeRecord, error) {
	eventNo := "" // 手动及历史记录为NULL，响应保留空字符串。
	if row.EventNo != nil {
		eventNo = *row.EventNo // 自动事件返回业务方原编号，不返回内部散列编号。
	}
	if row.ExpiresAt != nil && !row.ExpiresAt.After(now) {
		totals.Failed += totals.Pending // 未获Broker确认的过期记录，在响应中按失败计算。
		totals.Pending = 0
	}
	item := &membernoticepb.MemberNoticeRecord{
		Id:               row.ID,                                        // 会员通知主键。
		RequestNo:        row.RequestNo,                                 // 原创建编号。
		Titles:           make([]*membernoticepb.NoticeText, 0),         // 多语言标题。
		Contents:         make([]*membernoticepb.NoticeText, 0),         // 正文摘要，不覆盖库中原文。
		ReceiverCount:    int64(row.ReceiverCount),                      // 原指定会员数。
		BrokerAckedCount: totals.Acked,                                  // Broker确认数量，不代表会员收到。
		ReadCount:        totals.ReadCount,                              // 已有阅读时间的会员数。
		FailedCount:      totals.Failed,                                 // 已终止及过期未确认数量。
		Status:           memberRecordStatus(row, totals),               // 与SQL筛选相同的状态优先级。
		SenderId:         row.SenderID,                                  // 手动为原管理员，自动业务为0。
		CreatedAt:        row.CreatedAt.UnixMilli(),                     // 创建Unix毫秒。
		LastOperationAt:  max(row.CreatedAt.UnixMilli(), totals.LastMS), // 已持久化事件的最近毫秒。
		SourceCode:       row.SourceCode,                                // 自动事件来源，手动为空。
		EventNo:          eventNo,                                       // 自动事件原编号，手动NULL映射为空。
		EventType:        row.EventType,                                 // 自动模板编码，手动为空。
	}
	if err := json.Unmarshal(row.Titles, &item.Titles); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(row.Contents, &item.Contents); err != nil {
		return nil, err
	}
	if row.ScheduledAt != nil {
		item.ScheduledAt = row.ScheduledAt.UnixMilli() // NULL保持0，表示立即。
	}
	if row.ExpiresAt != nil {
		item.ExpiresAt = row.ExpiresAt.UnixMilli() // NULL保持0，表示不过期。
	}
	return item, nil
}

// memberRecordStatus 有待处理时区分是否尝试，全部原接收关系Broker确认才算成功。
func memberRecordStatus(row *ent.MemberNotice, totals memberRecordTotals) int64 {
	if totals.Pending > 0 {
		if totals.Touched == 0 {
			return 1
		}
		return 2
	}
	if totals.Count == int64(row.ReceiverCount) && totals.Count > 0 && totals.Acked == totals.Count {
		return 3
	}
	return 4
}

// recordError 保留取消与超时，SQL和解码细节只记录后端日志。
func recordError(logger logx.Logger, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	logger.Errorw("查询本站会员通知发送记录失败", logx.Field("error", err))
	return status.Error(codes.Internal, "查询会员通知发送记录失败，请稍后重试")
}

var recordLanguage = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)

// normalizeMemberRecord 只复制业务字段，不复制Proto内部锁，不接受前端指定分站或管理员。
func normalizeMemberRecord(ctx context.Context, in *membernoticepb.ListMemberNoticeRecordsRequest) (memberRecordFilter, error) {
	claims, err := operatorRecordIdentity(ctx) // 与正文详情和接收明细使用相同管理员范围。
	if err != nil {
		return memberRecordFilter{}, err
	}
	filter := memberRecordFilter{
		page:     max(in.GetPage(), 1), // 非正页码从1开始。
		size:     in.GetPageSize(),     // 非正数量下方补20。
		operator: claims.OperatorCode,  // Core核实的分站范围。
		now:      time.Now().UTC(),     // 本次筛选和状态汇总共用UTC过期判断时间。
		request: &membernoticepb.ListMemberNoticeRecordsRequest{ // 复制筛选条件，后续规范化不修改原请求。
			SearchField:  in.GetSearchField(),                // 标题或正文。
			Keyword:      strings.TrimSpace(in.GetKeyword()), // 搜索忽略首尾空白。
			LanguageCode: in.GetLanguageCode(),               // 精确匹配原语言编码。
			Status:       in.GetStatus(),                     // 0全部，1～4汇总状态。
			CreatedFrom:  in.GetCreatedFrom(),                // 所选时间起点毫秒。
			CreatedTo:    in.GetCreatedTo(),                  // 所选时间终点毫秒。
			TimeField:    in.GetTimeField(),                  // 创建或计划时间。
		},
	}
	if filter.size <= 0 {
		filter.size = 20 // 默认每页20条。
	}
	filter.size = min(filter.size, 100) // 限制摘要和当前页聚合数量。
	if filter.page > math.MaxInt32/filter.size {
		return filter, status.Error(codes.InvalidArgument, "页码超出范围")
	}
	return filter, validateMemberRecord(filter.request)
}

// validateMemberRecord 校验固定搜索字段和语言，动态文字仅作为绑定参数使用。
func validateMemberRecord(in *membernoticepb.ListMemberNoticeRecordsRequest) error {
	if in.SearchField == "" {
		in.SearchField = "title" // 默认按标题搜索。
	}
	if in.TimeField == "" {
		in.TimeField = "created_at" // 默认按创建时间筛选。
	}
	if in.Status < 0 || in.Status > 4 {
		return status.Error(codes.InvalidArgument, "发送状态须为0～4")
	}
	if in.SearchField != "title" && in.SearchField != "content" {
		return status.Error(codes.InvalidArgument, "search_field须为title或content")
	}
	if !utf8.ValidString(in.Keyword) || utf8.RuneCountInString(in.Keyword) > 200 || strings.ContainsRune(in.Keyword, 0) {
		return status.Error(codes.InvalidArgument, "搜索关键字须为不超过200字的有效文字")
	}
	if in.LanguageCode != "" && (len(in.LanguageCode) > 64 || !recordLanguage.MatchString(in.LanguageCode)) {
		return status.Error(codes.InvalidArgument, "语言编码格式无效")
	}
	return validateMemberRecordTime(in)
}

// validateMemberRecordTime 时间范围按UTC毫秒比较，含起止边界，0表示不限制。
func validateMemberRecordTime(in *membernoticepb.ListMemberNoticeRecordsRequest) error {
	if in.TimeField != "created_at" && in.TimeField != "send_at" {
		return status.Error(codes.InvalidArgument, "time_field须为created_at或send_at")
	}
	if in.CreatedFrom < 0 || in.CreatedTo < 0 || in.CreatedFrom > 253402300799999 || in.CreatedTo > 253402300799999 {
		return status.Error(codes.InvalidArgument, "时间须为0或有效的Unix毫秒")
	}
	if in.CreatedTo > 0 && in.CreatedFrom > in.CreatedTo {
		return status.Error(codes.InvalidArgument, "开始时间不能晚于结束时间")
	}
	return nil
}
