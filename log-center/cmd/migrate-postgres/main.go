package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"oa.98ent.com/p9/log-center/internal/catalog"
	"oa.98ent.com/p9/log-center/internal/dbpool"
	"oa.98ent.com/p9/log-center/internal/ingest"
	"oa.98ent.com/p9/log-center/secretconfig"
)

func main() {
	etcd := flag.String("etcd", "127.0.0.1:12379", "etcd endpoint")
	key := flag.String("key", "/log-center/secrets-rpc", "etcd credentials key")
	mongoURI := flag.String("mongo-uri", "", "target URI override; otherwise uses mongo_uri from etcd")
	database := flag.String("database", "log_center", "MongoDB target database")
	apply := flag.Bool("apply", false, "copy records into MongoDB")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := migrate(ctx, secretconfig.EtcdConf{Hosts: []string{*etcd}, Key: *key}, *mongoURI, *database, *apply); err != nil {
		log.Fatal(err)
	}
}

func migrate(ctx context.Context, etcd secretconfig.EtcdConf, mongoURI, database string, apply bool) error {
	var credentials struct {
		PostgresDSN string `yaml:"postgres_dsn"`
		MongoURI    string `yaml:"mongo_uri"`
	}
	if err := secretconfig.Load(ctx, etcd, &credentials); err != nil {
		return err
	}
	if mongoURI == "" {
		mongoURI = credentials.MongoURI
	}
	if credentials.PostgresDSN == "" || (apply && mongoURI == "") {
		return errors.New("migration requires postgres_dsn and an apply target MongoDB URI")
	}
	pg, err := pgx.Connect(ctx, credentials.PostgresDSN)
	if err != nil {
		return errors.New("connect to source PostgreSQL failed")
	}
	defer pg.Close(ctx)
	tx, err := pg.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	entries, err := readCatalog(ctx, tx)
	if err != nil {
		return fmt.Errorf("read source catalog: %w", err)
	}
	var cutoff time.Time
	err = tx.QueryRow(ctx, "SELECT retained_from FROM public.audit_retention WHERE singleton").Scan(&cutoff)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("read source retention: %w", err)
	}
	var pendingCount int64
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM public.ingest_pending WHERE NOT doris_written").Scan(&pendingCount); err != nil {
		return fmt.Errorf("count source Doris pending events: %w", err)
	}
	fmt.Printf("Source snapshot: catalog=%d, retention=%t, Doris pending=%d\n", len(entries), !cutoff.IsZero(), pendingCount)
	if !apply {
		return tx.Commit(ctx)
	}

	// 迁移顺序写入目标库，短生命周期命令无需保留最小空闲连接。
	store, err := ingest.OpenMongoEventStore(ctx, mongoURI, database, dbpool.MongoConfig{
		MaxPoolSize: 4, MaxConnIdleTime: time.Minute,
	})
	if err != nil {
		return err
	}
	defer store.Close(ctx)
	repository := catalog.NewMongoRepository(store.Database())
	if err := repository.EnsureIndexes(ctx); err != nil {
		return err
	}
	if err := repository.ImportSnapshot(ctx, entries); err != nil {
		return err
	}
	if !cutoff.IsZero() {
		if err := store.AdvanceRetention(ctx, cutoff); err != nil {
			return err
		}
	}
	if err := copyPending(ctx, tx, store); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Println("MongoDB migration completed")
	return nil
}

func readCatalog(ctx context.Context, tx pgx.Tx) ([]catalog.Document, error) {
	rows, err := tx.Query(ctx, `SELECT catalog_id, source, event_type, action_key,
		COALESCE(module_code, ''), COALESCE(menu_code, ''), action_name, COALESCE(display_key, ''),
		display_rules, ingest_rules, enabled FROM public.api_event_catalog ORDER BY catalog_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var docs []catalog.Document
	for rows.Next() {
		var d catalog.Document
		if err := rows.Scan(&d.ID, &d.Source, &d.EventType, &d.ActionKey, &d.ModuleCode, &d.MenuCode,
			&d.ActionName, &d.DisplayKey, &d.DisplayRules, &d.IngestRules, &d.Enabled); err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	return docs, rows.Err()
}

func copyPending(ctx context.Context, tx pgx.Tx, store *ingest.MongoEventStore) error {
	rows, err := tx.Query(ctx, `SELECT event_id, fingerprint, event, created_at
		FROM public.ingest_pending WHERE NOT doris_written ORDER BY event_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var fingerprint, event []byte
		var created time.Time
		if err := rows.Scan(&id, &fingerprint, &event, &created); err != nil {
			return err
		}
		if err := store.ImportPending(ctx, id, fingerprint, event, created); err != nil {
			return fmt.Errorf("copy Doris pending event %d: %w", id, err)
		}
	}
	return rows.Err()
}
