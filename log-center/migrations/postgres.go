package migrations

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed bootstrap_postgres.sql
var postgresSchema string

var ErrPostgresSchemaPermission = errors.New("grant CREATE on schema public and REFERENCES on existing parent tables, or apply the PostgreSQL bootstrap as a migration user")

const schemaLock = "SELECT pg_advisory_xact_lock(hashtextextended('public.api_event_catalog:import', 0))"

type tableDDL struct {
	name string
	sql  string
}

func postgresTables() ([]tableDDL, error) {
	body, _, ok := strings.Cut(postgresSchema, "COMMIT;")
	sections := strings.Split(body, "-- Log Center table: ")
	if !ok || len(sections) < 2 {
		return nil, errors.New("missing table definitions in Log Center PostgreSQL bootstrap")
	}
	tables := make([]tableDDL, 0, len(sections)-1)
	for _, section := range sections[1:] {
		name, ddl, _ := strings.Cut(section, "\n")
		name = strings.TrimSpace(name)
		if name == "" || !strings.HasPrefix(ddl, "CREATE TABLE IF NOT EXISTS "+name+" (") {
			return nil, fmt.Errorf("invalid table definition %q in Log Center PostgreSQL bootstrap", name)
		}
		tables = append(tables, tableDDL{name: name, sql: ddl})
	}
	return tables, nil
}

// EnsurePostgres creates missing tables in dependency order inside a transaction.
func EnsurePostgres(ctx context.Context, pool *pgxpool.Pool) error {
	tables, err := postgresTables()
	if err != nil {
		return err
	}
	names := make([]string, 0, len(tables))
	for _, table := range tables {
		names = append(names, table.name)
	}

	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, schemaLock); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
SELECT name FROM unnest($1::text[]) AS tables(name) WHERE to_regclass(name) IS NULL`, names)
		if err != nil {
			return err
		}
		missing, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		missingTables := make(map[string]bool, len(missing))
		for _, name := range missing {
			missingTables[name] = true
		}
		for _, table := range tables {
			if !missingTables[table.name] {
				continue
			}
			if _, err := tx.Exec(ctx, table.sql); err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == "42501" {
					return fmt.Errorf("initialize Log Center table %s: %w", table.name, ErrPostgresSchemaPermission)
				}
				return fmt.Errorf("initialize Log Center table %s: %w", table.name, err)
			}
		}
		return nil
	})
}
