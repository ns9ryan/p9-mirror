// 本文件负责Doris 连接、表结构检查和批量 SQL 写入。
package ingest

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-sql-driver/mysql"

	"oa.98ent.com/p9/log-center/internal/dbpool"
)

//go:embed bootstrap_doris.sql
var dorisBootstrapSQL string

// The bootstrap defines the audit table first and the API details table second.
var dorisDDL, dorisDetailsDDL, _ = strings.Cut(dorisBootstrapSQL, ";")

var dorisVersion = regexp.MustCompile(`(?i)\bdoris(?:\s+version)?[-\s]+v?(\d+)\.(\d+)\.(\d+)`)

type Doris struct {
	db      *sql.DB
	Version string
}

// OpenDoris 使用默认连接池参数打开 Doris 连接。
func OpenDoris(ctx context.Context, dsn string) (*Doris, error) {
	return OpenDorisWithPool(ctx, dsn, dbpool.Config{MaxOpenConns: 2, MaxIdleConns: 2})
}

// OpenDorisWithPool 按指定连接池配置连接 Doris 并检查版本。
func OpenDorisWithPool(ctx context.Context, dsn string, pool dbpool.Config) (*Doris, error) {
	d, err := NewDorisWithPool(dsn, pool)
	if err != nil {
		return nil, err
	}
	if err := d.loadVersion(ctx); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// NewDorisWithPool 校验 DSN 并初始化连接池，延后实际数据库探测。
func NewDorisWithPool(dsn string, pool dbpool.Config) (*Doris, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, errors.New("invalid Doris DSN")
	}
	return NewDorisWithConfig(cfg, pool)
}

// NewDorisWithConfig 使用已解析的驱动配置建池，避免将密码重新拼入 DSN。
func NewDorisWithConfig(cfg *mysql.Config, pool dbpool.Config) (*Doris, error) {
	cfg = cfg.Clone()
	if cfg.DBName != "ns9_statistics" {
		return nil, errors.New("Doris consumer requires database ns9_statistics")
	}
	cfg.InterpolateParams = true
	cfg.ParseTime = true
	cfg.MultiStatements = false
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, errors.New("invalid Doris connection options")
	}
	db := sql.OpenDB(connector)
	pool.Apply(db)
	return &Doris{db: db}, nil
}

// loadVersion 读取 Doris 的版本标识并验证兼容性。
func (d *Doris) loadVersion(ctx context.Context) error {
	var version string
	if err := d.db.QueryRowContext(ctx, "SELECT @@version_comment").Scan(&version); err != nil {
		return fmt.Errorf("read Doris version: %w", err)
	}
	if err := checkDorisVersion(version); err != nil {
		return err
	}
	d.Version = version
	return nil
}

// checkIngest 检查 Doris 版本和审计表能否用于补写。
func (d *Doris) checkIngest(ctx context.Context) error {
	if err := d.loadVersion(ctx); err != nil {
		return err
	}
	return d.Probe(ctx)
}

// checkDorisVersion 验证数据库返回的版本标识属于受支持的 Doris 服务。
func checkDorisVersion(version string) error {
	match := dorisVersion.FindStringSubmatch(version)
	if match != nil {
		major, _ := strconv.Atoi(match[1])
		minor, _ := strconv.Atoi(match[2])
		patch, _ := strconv.Atoi(match[3])
		if major == 3 || major == 4 || major == 2 && (minor > 1 || minor == 1 && patch >= 8) {
			return nil
		}
	}
	return fmt.Errorf("unsupported Doris build %q; this schema requires Doris 2.1.8+, 3.x or 4.x", version)
}

// Close 关闭 Doris 的 SQL 连接池。
func (d *Doris) Close() error { return d.db.Close() }

// Probe 验证 Doris 两张审计表中补写依赖的列可以查询。
func (d *Doris) Probe(ctx context.Context) error {
	for _, statement := range []string{
		"SELECT event_id, operator_code, menu_code, module_code, action_key, payload, before_snapshot, after_snapshot FROM audit_events LIMIT 0",
		"SELECT event_id, event_type, description_key, session_id, catalog_id, action_name, fail_reason FROM api_events LIMIT 0",
	} {
		rows, err := d.db.QueryContext(ctx, statement)
		if err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}

// DDL 按给定桶数和副本数生成 Doris 审计主表 DDL。
func (d *Doris) DDL(buckets, replicas int) (string, error) {
	return renderDDL(dorisDDL, buckets, replicas)
}

// DetailsDDL 按给定桶数和副本数生成 Doris 明细表 DDL。
func (d *Doris) DetailsDDL(buckets, replicas int) (string, error) {
	return renderDDL(dorisDetailsDDL, buckets, replicas)
}

// renderDDL 校验 Doris 表参数并替换建表脚本中的默认值。
func renderDDL(ddl string, buckets, replicas int) (string, error) {
	if buckets < 1 || buckets > 128 || replicas < 1 || replicas > 9 {
		return "", errors.New("Doris buckets must be 1–128 and replicas must be 1–9")
	}
	const defaultBuckets = "DISTRIBUTED BY HASH(event_id, operator_code) BUCKETS 8"
	const defaultReplicas = `"replication_num" = "1"`
	if !strings.Contains(ddl, defaultBuckets) || !strings.Contains(ddl, defaultReplicas) {
		return "", errors.New("Doris DDL is missing the default distribution or replication setting")
	}
	return strings.NewReplacer(
		defaultBuckets, "DISTRIBUTED BY HASH(event_id, operator_code) BUCKETS "+strconv.Itoa(buckets),
		defaultReplicas, `"replication_num" = "`+strconv.Itoa(replicas)+`"`,
	).Replace(ddl), nil
}

// writeBatch 在同一个 Doris 连接上设置会话变量并批量写入两张审计表。
func (d *Doris) writeBatch(ctx context.Context, rows []row) error {
	conn, err := d.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// 在执行 INSERT 的同一连接上关闭异步 Group Commit，并启用严格写入。
	// 两张表成功后，补写 worker 才会更新 MongoDB 的补写状态。
	for _, statement := range []string{"SET group_commit = 'off_mode'", "SET enable_insert_strict = true"} {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	const prefix = "INSERT INTO audit_events (event_id, operator_code, event_time, event_type, source, trace_id, outcome, payload, before_snapshot, after_snapshot, menu_code, module_code, action_key) VALUES "
	const tuple = "(?,?,?,?,?,?,?,?,?,?,?,?,?)"
	var query strings.Builder
	query.WriteString(prefix)
	args := make([]any, 0, 13*len(rows))
	for i, r := range rows {
		if i != 0 {
			query.WriteByte(',')
		}
		query.WriteString(tuple)
		args = append(args, r.EventID, r.SiteCode, r.OccurredAt.UTC().Format("2006-01-02 15:04:05.000"),
			r.EventType, r.Source, r.TraceID, r.Outcome, jsonText(r.Payload), jsonText(r.BeforeSnapshot), jsonText(r.AfterSnapshot),
			r.MenuCode, r.ModuleCode, r.ActionKey)
	}
	if _, err := conn.ExecContext(ctx, query.String(), args...); err != nil {
		return err
	}
	return writeDorisDetails(ctx, conn, rows)
}

// detailColumns is the Doris api_events column order used by the batch writer.
const detailColumns = "event_type, trace_id, outcome, actor_id, actor_account, actor_type, " +
	"action_key, description_key, menu_code, module_code, target_type, target_id, " +
	"account, subject_type, login_type, client_ip, location, device_type, udid, session_id, catalog_id, action_name, fail_reason"

// writeDorisDetails 按 api_events 列顺序组装并执行批量插入。
func writeDorisDetails(ctx context.Context, conn *sql.Conn, rows []row) error {
	const prefix = "INSERT INTO api_events (event_id, operator_code, event_time, " + detailColumns + ") VALUES "
	var query strings.Builder
	query.WriteString(prefix)
	var args []any
	for i, r := range rows {
		if i != 0 {
			query.WriteByte(',')
		}
		a := r.detail()
		values := []any{a.EventID, a.OperatorCode, a.OccurredAt.UTC().Format("2006-01-02 15:04:05.000"),
			a.EventType, a.TraceID, a.Outcome, a.ActorID, a.ActorAccount, a.ActorType, a.ActionKey, a.DescriptionKey, a.MenuCode, a.ModuleCode,
			a.TargetType, a.TargetID, a.Account, a.SubjectType, a.LoginType, a.ClientIP, jsonText(a.Location), a.DeviceType, a.UDID, a.SessionID, a.CatalogID, a.ActionName, a.FailReason}
		query.WriteString("(" + strings.Repeat("?,", len(values)-1) + "?)")
		args = append(args, values...)
	}
	_, err := conn.ExecContext(ctx, query.String(), args...)
	return err
}

// jsonText 将已有 JSON 转成 Doris 写入参数，空值使用 SQL NULL。
func jsonText(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
