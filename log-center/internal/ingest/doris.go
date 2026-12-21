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

func OpenDoris(ctx context.Context, dsn string) (*Doris, error) {
	return OpenDorisWithPool(ctx, dsn, dbpool.Config{MaxOpenConns: 2, MaxIdleConns: 2})
}

func OpenDorisWithPool(ctx context.Context, dsn string, pool dbpool.Config) (*Doris, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, errors.New("invalid Doris DSN")
	}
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
	var version string
	if err := db.QueryRowContext(ctx, "SELECT @@version_comment").Scan(&version); err != nil {
		db.Close()
		return nil, fmt.Errorf("read Doris version: %w", err)
	}
	if err := checkDorisVersion(version); err != nil {
		db.Close()
		return nil, err
	}
	return &Doris{db: db, Version: version}, nil
}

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

func (d *Doris) Close() error { return d.db.Close() }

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

func (d *Doris) QueryContext(ctx context.Context, statement string, args ...any) (*sql.Rows, error) {
	return d.db.QueryContext(ctx, statement, args...)
}

func (d *Doris) DDL(buckets, replicas int) (string, error) {
	return renderDDL(dorisDDL, buckets, replicas)
}

func (d *Doris) DetailsDDL(buckets, replicas int) (string, error) {
	return renderDDL(dorisDetailsDDL, buckets, replicas)
}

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

func (d *Doris) writeBatch(ctx context.Context, rows []row) error {
	conn, err := d.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// 在执行 INSERT 的同一连接上关闭异步 Group Commit，并启用严格写入。
	// 消费者拿到写入成功回执后，才提交该批 Kafka Offset。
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

func jsonText(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
