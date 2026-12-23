package inboxservicelogic

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/noticeread"
	"oa.98ent.com/p9/operator-message/rpc/ent/operatornotice"
	"oa.98ent.com/p9/operator-message/rpc/ent/predicate"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/inboxpb"
)

// inboxIdentity 读取内部API传递的管理员身份；请求参数不能覆盖站点和账号。
func inboxIdentity(ctx context.Context) (*ctxdata.Claims, error) {
	claims := ctxdata.ClaimsFromCtx(ctx)
	if !validOperatorClaims(claims) {
		return nil, status.Error(codes.Unauthenticated, "需要分站管理员身份")
	}
	return claims, nil
}

// validOperatorClaims 保留本站管理员、有效用户ID和访问令牌要求，不接受总站或缺站点的身份。
func validOperatorClaims(claims *ctxdata.Claims) bool {
	if claims == nil {
		return false
	}
	return claims.UserID > 0 && claims.UserType.IsOperator() && claims.OperatorCode != "" &&
		!claims.IsPlatform && claims.TokenType.IsAccess()
}

// visibleNotices 构造本站有效且当前管理员未清空的通知查询，不补写个人状态。
func visibleNotices(db *ent.Client, claims *ctxdata.Claims, now time.Time) *ent.OperatorNoticeQuery {
	return db.OperatorNotice.Query().
		Where(operatornotice.OperatorCodeEQ(claims.OperatorCode), operatornotice.Or(
			operatornotice.ExpiresAtIsNil(), operatornotice.ExpiresAtGT(now),
		), excludeNoticeStates(claims, false))
}

// excludeNoticeStates 在数据库子查询中排除个人清空记录；unread为true时同时排除已读记录。
func excludeNoticeStates(claims *ctxdata.Claims, unread bool) predicate.OperatorNotice {
	return func(selector *sql.Selector) {
		table := sql.Table(noticeread.Table)
		state := sql.NotNull(table.C(noticeread.FieldDeletedAt)) // 删除时间有值即隐藏，不要求先阅读。
		if unread {
			state = sql.Or(state, sql.NotNull(table.C(noticeread.FieldReadAt)))
		}
		// 只构造当前分站及管理员的子查询，随外层通知查询一起执行，不读取其他人的状态。
		states := sql.Select(table.C(noticeread.FieldNoticeID)).
			From(table).
			Where(sql.And(sql.EQ(table.C(noticeread.FieldOperatorCode), claims.OperatorCode),
				sql.EQ(table.C(noticeread.FieldUserID), claims.UserID), state))
		selector.Where(sql.NotIn(selector.C(operatornotice.FieldID), states))
	}
}

// noticeInfo 转换已保存正文；列表明确省略正文，已读只属于当前管理员。
func noticeInfo(row *ent.OperatorNotice, read *ent.NoticeRead, detail bool) (*inboxpb.NoticeInfo, error) {
	out := &inboxpb.NoticeInfo{
		Id:         row.ID,                     // 分站本地主键。
		MessageId:  row.MessageID,              // 总站通知编号。
		Type:       string(row.Type),           // 官方通知。
		ReceivedAt: row.ReceivedAt.UnixMilli(), // 首次保存时间。
	}
	if err := json.Unmarshal(row.Titles, &out.Titles); err != nil {
		return nil, err
	}
	if detail {
		// 详情才解码正文，列表仅返回标题，避免加载并传输完整正文。
		if err := json.Unmarshal(row.Contents, &out.Contents); err != nil {
			return nil, err
		}
	}
	if row.ExpiresAt != nil {
		out.ExpiresAt = row.ExpiresAt.UnixMilli()
	}
	if read != nil && read.ReadAt != nil {
		out.IsRead = true                    // 只映射响应，不向通知表写入统一已读字段。
		out.ReadAt = read.ReadAt.UnixMilli() // 当前管理员首次阅读时间，未读时保留默认0。
	}
	return out, nil
}

// inboxError 已知错误保留语义；内部故障只在服务日志记录，对外返回通用信息。
func inboxError(logger logx.Logger, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	if ent.IsNotFound(err) {
		return status.Error(codes.NotFound, "通知不存在或已过期")
	}
	logger.Errorw("处理分站通知或个人状态失败", logx.Field("error", err))
	return status.Error(codes.Internal, "通知服务处理失败，请稍后重试")
}

// changeNotices 在同一可重复读事务中分批改变个人状态，快照之外新接收的通知不受影响。
func changeNotices(ctx context.Context, db *ent.Client, claims *ctxdata.Claims, clear bool) (int64, error) {
	tx, err := db.BeginTx(ctx, &stdsql.TxOptions{
		Isolation: stdsql.LevelRepeatableRead, // 固定接收范围，防止分批期间持续纳入新通知。
	})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()                                // 查询、批量写入、提交任一步失败都回滚，不留下部分已读或部分清空。
	now := time.Now().UTC().Truncate(time.Millisecond) // 整次操作共用毫秒时间，兼容现有时间精度。
	change := noticeChange{
		clear: clear, // 本次仅处理阅读或清空中的一种状态。
		at:    now,   // 所有批次共用同一操作时间。
	}
	var count, after int64
	for {
		query := visibleNotices(tx.Client(), claims, now).
			Where(operatornotice.IDGT(after))
		if !clear {
			query.Where(excludeNoticeStates(claims, true)) // 全部已读只处理有效未读，保留原阅读时间。
		}
		// 按主键每批最多500条，只取ID，不把标题正文加载进内存，也不使用变动的分页偏移。
		ids, queryErr := query.
			Order(ent.Asc(operatornotice.FieldID)).
			Limit(500).
			IDs(ctx)
		if queryErr != nil {
			return 0, queryErr
		}
		if len(ids) == 0 {
			break
		}
		if err = saveNoticeStates(ctx, tx.Client(), claims, ids, change); err != nil {
			return 0, err // 此批已执行也未提交，失败由事务统一回滚。
		}
		count += int64(len(ids))
		after = ids[len(ids)-1] // 仅推进本次事务内的扫描位置，不持久化账号游标。
	}
	if err = tx.Commit(); err != nil { // 所有批次一起提交成功，才返回完成数量。
		return 0, err
	}
	return count, nil
}

// noticeChange 区分本次批量阅读或清空，时间只用于所选的状态字段。
type noticeChange struct {
	clear bool      // true只写删除时间，false只写阅读时间。
	at    time.Time // 同一事务各批次共用的UTC毫秒时间。
}

// saveNoticeStates 批量写个人状态，按分站、用户、通知唯一键合并，不修改共享通知正文。
func saveNoticeStates(ctx context.Context, db *ent.Client, claims *ctxdata.Claims, ids []int64, change noticeChange) error {
	builders := make([]*ent.NoticeReadCreate, 0, len(ids))
	for _, id := range ids {
		builder := db.NoticeRead.Create().
			SetOperatorCode(claims.OperatorCode). // 已认证的分站身份。
			SetUserID(claims.UserID).             // 只改变当前管理员。
			SetNoticeID(id)                       // 已在事务快照内核实的有效通知。
		if change.clear {
			builder.SetDeletedAt(change.at) // 未读直接清空只写此时间，read_at保留NULL。
		} else {
			builder.SetReadAt(change.at) // 首次批量阅读时间，不写删除字段。
		}
		builders = append(builders, builder)
	}
	field := noticeread.FieldReadAt
	table := sql.Dialect(dialect.Postgres).Table(noticeread.Table) // UPSERT条件显式限定原表，避免与excluded列歧义。
	condition := sql.And(sql.IsNull(table.C(noticeread.FieldReadAt)), sql.IsNull(table.C(noticeread.FieldDeletedAt)))
	if change.clear {
		field = noticeread.FieldDeletedAt
		condition = sql.IsNull(table.C(field))
	}
	// 冲突时只补空的目标状态：清空保留阅读时间；已读保留首次时间且绝不恢复已清空通知。
	return db.NoticeRead.CreateBulk(builders...).
		OnConflict(sql.ConflictColumns(noticeread.FieldOperatorCode, noticeread.FieldUserID, noticeread.FieldNoticeID),
			sql.UpdateWhere(condition)).
		Update(func(update *ent.NoticeReadUpsert) {
			update.Set(field, change.at) // 仅填阅读或清空时间，不覆盖另一状态及身份字段。
		}).
		Exec(ctx)
}
