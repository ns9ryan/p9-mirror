package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"regexp"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/ent/user"
	pb "oa.98ent.com/p9/core/rpc/types/core"
)

// CheckMaintenanceLogin 只读分站operator-base维护状态；登录和刷新均复用，缺表或查询失败不签发Token。
func (d *Deps) CheckMaintenanceLogin(ctx context.Context, operator string) error {
	if !d.IsOperatorMode() || operator == "" {
		return nil
	}
	if d.MaintenanceDB == nil {
		return status.Error(codes.Unavailable, "分站维护状态存储未配置")
	}
	now := time.Now().UTC() // 本次登录或刷新只取一次时间，到结束时刻立即放行自动计划。
	table := sql.Table("sys_operator_maintenance")
	query, args := sql.Dialect(d.MaintenanceDB.Dialect()).
		Select(table.C("id")).
		From(table).
		Where(sql.And(sql.EQ(table.C("operator_code"), operator),
			sql.Or(sql.EQ(table.C("auto_open"), false), sql.GT(table.C("ends_at"), now)),
			sql.Or(
				sql.EQ(table.C("is_active"), true),
				sql.And(sql.EQ(table.C("action"), "apply"), sql.EQ(table.C("ended"), false),
					sql.LTE(table.C("starts_at"), now)), // 手动模式仍须明确开放。
			))).
		Limit(1).
		Query()
	var rows sql.Rows
	if err := d.MaintenanceDB.Query(ctx, query, args, &rows); err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return xerr.Forbidden("auth.operatorMaintaining")
	}
	return rows.Err()
}

// sessionTask 锁住base当前计划，防止检查后计划已取消却继续改Salt；只读base业务记录。
func (d *Deps) sessionTask(ctx context.Context, tx dialect.Tx, eventID int64, operator string) (time.Time, error) {
	now := time.Now().UTC() // 核对自动结束和单独踢线时效，防止到期后继续执行维护踢线。
	event := sql.Table("maintenance_event").As("e")
	plan := sql.Table("sys_operator_maintenance").As("m")
	query, args := sql.Dialect(d.MaintenanceDB.Dialect()).
		Select(event.C("created_at")).
		From(event).
		Join(plan).
		On(event.C("operator_code"), plan.C("operator_code")).
		Where(sql.And(sql.EQ(event.C("id"), eventID), sql.EQ(event.C("operator_code"), operator),
			sql.ColumnsEQ(event.C("revision"), plan.C("revision")), sql.EQ(event.C("acknowledged"), false),
			sql.EQ(event.C("logout_completed"), false), sql.Or(
				sql.And(sql.EQ(event.C("kind"), "maintenance_started"), sql.EQ(plan.C("ended"), false),
					sql.Or(sql.EQ(plan.C("auto_open"), false), sql.GT(plan.C("ends_at"), now))),
				sql.And(sql.EQ(event.C("kind"), "force_logout"),
									sql.GTE(event.C("created_at"), now.Add(-5*time.Minute)))))).
		ForUpdate(sql.WithLockTables("m")). // 与base更新计划互斥，锁持续到本次用户更新提交。
		Query()
	var rows sql.Rows
	if err := tx.Query(ctx, query, args, &rows); err != nil {
		return time.Time{}, err
	}
	defer rows.Close()
	if rows.Next() {
		var createdAt time.Time
		if err := rows.Scan(&createdAt); err != nil {
			return time.Time{}, err
		}
		return createdAt, nil
	}
	if err := rows.Err(); err != nil {
		return time.Time{}, err
	}
	return time.Time{}, status.Error(codes.FailedPrecondition, "踢线任务已取消、过期或处理完成")
}

// sessionRequest 复用原服务密钥校验；业务任务须属于当前分站。
func (d *Deps) sessionRequest(ctx context.Context, eventID int64, operator string) error {
	if err := d.AuthorizeMaintenance(ctx); err != nil {
		return err
	}
	if eventID <= 0 || !maintenanceCode.MatchString(operator) {
		return status.Error(codes.InvalidArgument, "踢线身份无效")
	}
	if d.MaintenanceDB == nil {
		return status.Error(codes.Unavailable, "分站维护状态存储未配置")
	}
	return nil
}

// SessionVersions 返回最多200个会话摘要；base保存本页快照后批量撤销，重试沿用原摘要。
func (d *Deps) SessionVersions(ctx context.Context, in *pb.SessionVersionsReq) (*pb.SessionVersionsResp, error) {
	if err := d.sessionRequest(ctx, in.GetEventId(), in.GetOperatorCode()); err != nil {
		return nil, err
	}
	if in.GetAfterUserId() < 0 {
		return nil, status.Error(codes.InvalidArgument, "管理员分页位置无效")
	}
	tx, err := d.MaintenanceDB.Tx(ctx) // 短事务仅核对任务，不持锁等待RPC。
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	createdAt, err := d.sessionTask(ctx, tx, in.EventId, in.OperatorCode) // 任务生成时间，只限制当时已经存在的账号。
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	rows, err := d.Client.User.Query().
		Where(user.OperatorCodeEQ(in.OperatorCode), user.DeletedAtIsNil(), user.IDGT(in.AfterUserId),
			user.CreatedAtLTE(createdAt)).
		Order(user.ByID()).
		Select(user.FieldID, user.FieldSalt). // 只读取目标ID和Salt，不装载密码等无关字段。
		Limit(200).
		All(ctxdata.SkipTenant(ctx))
	if err != nil {
		return nil, err
	}
	result := &pb.SessionVersionsResp{
		Users: make([]*pb.UserSessionVersion, 0, len(rows)), // 空页也明确返回数组。
	}
	for _, row := range rows {
		digest := sha256.Sum256([]byte(row.Salt)) // 只传不可逆摘要，不把Salt存到base或日志。
		result.Users = append(result.Users, &pb.UserSessionVersion{
			UserId:   row.ID,                        // 当前分站管理员。
			SaltHash: hex.EncodeToString(digest[:]), // 首次会话版本摘要。
		})
	}
	return result, nil
}

// RevokeUserSession 同一事务核对当前任务并锁住用户；摘要不匹配则保留用户的新会话。
func (d *Deps) RevokeUserSession(ctx context.Context, in *pb.RevokeUserSessionReq) (*pb.RevokeUserSessionResp, error) {
	if err := d.sessionRequest(ctx, in.GetEventId(), in.GetOperatorCode()); err != nil {
		return nil, err
	}
	if _, err := hex.DecodeString(in.GetExpectedSaltHash()); err != nil || len(in.GetExpectedSaltHash()) != 64 ||
		in.GetUserId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "管理员会话版本无效")
	}
	tx, err := d.MaintenanceDB.Tx(ctx) // 计划验证与单个用户Salt更新共用本库事务。
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()                                                   // 失败不保留局部更新，agent重试同一摘要。
	createdAt, err := d.sessionTask(ctx, tx, in.EventId, in.OperatorCode) // 任务生成时间，只限制当时已经存在的账号。
	if err != nil {
		return nil, err
	}
	changed, err := d.revokeSessionVersion(ctx, tx, in, createdAt)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &pb.RevokeUserSessionResp{
		Changed: changed, // false表示已处理、已换会话或用户已删除。
	}, nil
}

// revokeSessionVersion 使用原Salt生成函数，只更新原用户表，不创建维护表。
func (d *Deps) revokeSessionVersion(ctx context.Context, tx dialect.Tx, in *pb.RevokeUserSessionReq, createdAt time.Time) (bool, error) {
	table := sql.Table(user.Table)
	query, args := sql.Dialect(d.MaintenanceDB.Dialect()).
		Select(table.C(user.FieldSalt)).
		From(table).
		Where(sql.And(sql.EQ(table.C(user.FieldID), in.UserId),
			sql.EQ(table.C(user.FieldOperatorCode), in.OperatorCode), sql.IsNull(table.C(user.FieldDeletedAt)),
				sql.LTE(table.C(user.FieldCreatedAt), createdAt))).
		ForUpdate(). // 改Salt和重复踢线按此用户串行处理；普通登录不换Salt。
		Query()
	var rows sql.Rows
	if err := tx.Query(ctx, query, args, &rows); err != nil {
		return false, err
	}
	var old string
	if rows.Next() {
		if err := rows.Scan(&old); err != nil {
			rows.Close()
			return false, err
		}
	}
	err := rows.Err()
	rows.Close() // 同连接执行更新前先释放查询结果。
	if err != nil {
		return false, err
	}
	digest := sha256.Sum256([]byte(old))
	if old == "" || hex.EncodeToString(digest[:]) != in.ExpectedSaltHash {
		return false, nil
	}
	salt, err := RandomSalt() // 复用Core已有生成逻辑，不改原LogoutAll和RotateSalt。
	if err != nil {
		return false, err
	}
	query, args = sql.Dialect(d.MaintenanceDB.Dialect()).
		Update(user.Table).
		Set(user.FieldSalt, salt).                  // 仅改变会话版本，不修改角色、密码或权限。
		Set(user.FieldUpdatedAt, time.Now().UTC()). // 沿用原用户变更时间语义。
		Where(sql.EQ(user.FieldID, in.UserId)).
		Query()
	return true, tx.Exec(ctx, query, args, nil)
}

var maintenanceCode = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`) // 分站编码和投递编号限1～64位，首位为字母或数字。

// AuthorizeMaintenance 核对agent独立服务凭据；缺配置拒绝维护请求，不影响原服务启动。
func (d *Deps) AuthorizeMaintenance(ctx context.Context) error {
	// 复用Core原有模式判断，维护写操作只允许在分站执行。
	if !d.IsOperatorMode() {
		return status.Error(codes.PermissionDenied, "只有分站Core允许维护后台")
	}
	values := metadata.ValueFromIncomingContext(ctx, "x-maintenance-key") // 读取agent服务密钥，不使用管理员登录Token。
	if len(values) != 1 || len(values[0]) < 32 || len(values[0]) > 256 {
		return status.Error(codes.Unauthenticated, "维护服务凭据无效")
	}
	expected, err := hex.DecodeString(d.MaintenanceSecretHash) // 把配置中的密钥哈希转为字节，供后面比较。
	actual := sha256.Sum256([]byte(values[0]))                 // 不记录密钥，配置保存SHA-256。
	// 使用固定时间比较密钥哈希，避免按字符比较泄露匹配情况。
	if err != nil || len(expected) != sha256.Size || subtle.ConstantTimeCompare(expected, actual[:]) != 1 {
		return status.Error(codes.Unauthenticated, "维护服务凭据无效")
	}
	return nil
}
