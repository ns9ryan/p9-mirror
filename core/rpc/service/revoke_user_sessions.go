package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/core/rpc/ent/user"
	pb "oa.98ent.com/p9/core/rpc/types/core"
)

// RevokeUserSessions 验证agent凭据及当前任务后，在同一事务中核对整页旧快照并批量改盐。
// 不匹配的用户算已处理但不更新；任一数据库操作失败整批回滚，结果未知时重试原快照。
func (d *Deps) RevokeUserSessions(ctx context.Context, in *pb.RevokeUserSessionsReq) (*pb.RevokeUserSessionsResp, error) {
	if err := d.sessionRequest(ctx, in.GetEventId(), in.GetOperatorCode()); err != nil {
		return nil, err
	}
	if err := validateSessionBatch(in.GetUsers()); err != nil {
		return nil, err
	}
	tx, err := d.MaintenanceDB.Tx(ctx) // 复用本库连接；任务行锁和本页用户更新共用短事务。
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()                                                   // 查询、随机盐生成、批量更新或提交失败均不保留本页局部更新。
	createdAt, err := d.sessionTask(ctx, tx, in.EventId, in.OperatorCode) // 锁住当前计划，取消或改期不能穿插。
	if err != nil {
		return nil, err
	}
	changes, err := d.sessionBatchChanges(ctx, tx, in, createdAt) // 一次锁定本页用户，再逐人核对原摘要。
	if err != nil {
		return nil, err
	}
	if err = d.updateSessionBatch(ctx, tx, in.OperatorCode, changes); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil { // 整页已核对及实际更新一起提交，成功后agent才确认base进度。
		return nil, err
	}
	return &pb.RevokeUserSessionsResp{
		ProcessedCount: int32(len(in.Users)), // 跳过旧摘要不匹配、已删除或新建用户也算核对完成。
		ChangedCount:   int32(len(changes)),  // 本事务实际更新人数，不含跳过项。
	}, nil
}

// validateSessionBatch 限制每页1～200人且ID严格递增，重复ID和非法摘要在开启事务前拒绝。
func validateSessionBatch(users []*pb.UserSessionVersion) error {
	if len(users) == 0 || len(users) > 200 {
		return status.Error(codes.InvalidArgument, "管理员会话批次数量须为1至200人")
	}
	var last int64
	for _, item := range users {
		_, err := hex.DecodeString(item.GetSaltHash())
		if item.GetUserId() <= last || len(item.GetSaltHash()) != 64 || err != nil {
			return status.Error(codes.InvalidArgument, "管理员会话批次ID或摘要无效")
		}
		last = item.UserId // 升序锁用户，避免并发维护任务反向加锁。
	}
	return nil
}

// sessionSaltChange 仅在Core事务内保存匹配用户的旧盐和独立新盐，不传到base或日志。
type sessionSaltChange struct {
	id      int64  // 当前分站且在任务创建时已存在的管理员。
	oldSalt string // 查询时加锁读取，用于批量UPDATE的版本条件。
	salt    string // 复用原RandomSalt为每个用户单独生成。
}

// sessionBatchChanges 只锁本分站、未删除、任务创建前存在的目标用户，一次查询至多200人。
func (d *Deps) sessionBatchChanges(ctx context.Context, tx dialect.Tx, in *pb.RevokeUserSessionsReq, createdAt time.Time) ([]sessionSaltChange, error) {
	ids := make([]any, 0, len(in.Users))
	expected := make(map[int64]string, len(in.Users))
	for _, item := range in.Users {
		ids = append(ids, item.UserId)
		expected[item.UserId] = item.SaltHash // 只比较base原快照，重试不重新读取并覆盖摘要。
	}
	table := sql.Table(user.Table)
	query, args := sql.Dialect(d.MaintenanceDB.Dialect()).
		Select(table.C(user.FieldID), table.C(user.FieldSalt)).
		From(table).
		Where(sql.And(sql.In(table.C(user.FieldID), ids...),
			sql.EQ(table.C(user.FieldOperatorCode), in.OperatorCode), sql.IsNull(table.C(user.FieldDeletedAt)),
			sql.LTE(table.C(user.FieldCreatedAt), createdAt))).
		OrderBy(table.C(user.FieldID)).
		ForUpdate(). // 与改密码、其他改盐操作互斥，持锁直到本页更新提交。
		Query()
	var rows sql.Rows
	if err := tx.Query(ctx, query, args, &rows); err != nil {
		return nil, err
	}
	defer rows.Close() // 返回前关闭结果集，同连接随后执行批量UPDATE。
	changes := make([]sessionSaltChange, 0, len(in.Users))
	for rows.Next() {
		var id int64
		var old string
		if err := rows.Scan(&id, &old); err != nil {
			return nil, err
		}
		digest := sha256.Sum256([]byte(old))
		if old == "" || hex.EncodeToString(digest[:]) != expected[id] {
			continue // 已处理或盐已改变时跳过，不能再次踢掉新会话。
		}
		salt, err := RandomSalt() // 每个人独立生成新盐，不让同一批用户共用一个盐。
		if err != nil {
			return nil, err
		}
		changes = append(changes, sessionSaltChange{
			id:      id,   // 仅当前已加锁且原摘要匹配的目标用户。
			oldSalt: old,  // UPDATE再次附加旧盐条件，不无条件覆盖用户。
			salt:    salt, // 当前用户独立的新会话版本。
		})
	}
	return changes, rows.Err()
}

// updateSessionBatch 通过一条CASE UPDATE写入整页独立新盐，只修改Salt和更新时间。
func (d *Deps) updateSessionBatch(ctx context.Context, tx dialect.Tx, operator string, changes []sessionSaltChange) error {
	if len(changes) == 0 {
		return nil // 重试整批均已处理时不再UPDATE，仍可确认原页进度。
	}
	versions := make([]*sql.Predicate, 0, len(changes))
	for _, item := range changes {
		versions = append(versions, sql.And(sql.EQ(user.FieldID, item.id), sql.EQ(user.FieldSalt, item.oldSalt)))
	}
	query, args := sql.Dialect(d.MaintenanceDB.Dialect()).
		Update(user.Table).
		Set(user.FieldSalt, sessionBatchSalt(changes)). // 每个ID对应独立的新盐，绑定参数不拼接用户数据。
		Set(user.FieldUpdatedAt, time.Now().UTC()).     // 整批共用本次UTC更新时间，不改角色、密码或权限。
		Where(sql.And(sql.EQ(user.FieldOperatorCode, operator), sql.IsNull(user.FieldDeletedAt), sql.Or(versions...))).
		Query()
	var result sql.Result
	if err := tx.Exec(ctx, query, args, &result); err != nil { // 本条批量写入仍在外层事务，尚未提交。
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != int64(len(changes)) {
		return status.Error(codes.Aborted, "管理员会话批次发生变化，请使用原快照重试")
	}
	return nil
}

// sessionBatchSalt 构造按用户ID选择新盐的CASE表达式；ID和盐全部使用SQL参数绑定。
func sessionBatchSalt(changes []sessionSaltChange) sql.Querier {
	return sql.ExprFunc(func(b *sql.Builder) {
		b.WriteString("CASE ")
		b.Ident(user.FieldID)
		for _, item := range changes {
			b.WriteString(" WHEN ")
			b.Arg(item.id)
			b.WriteString(" THEN ")
			b.Arg(item.salt)
		}
		b.WriteString(" ELSE ")
		b.Ident(user.FieldSalt)
		b.WriteString(" END")
	})
}
