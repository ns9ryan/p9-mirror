package query

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresTypedQueryUsesSiteAndSoftDeletion(t *testing.T) {
	dsn := os.Getenv("LOG_CENTER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set LOG_CENTER_TEST_POSTGRES_DSN with migrations 001, 006 and 007 applied")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	base := time.Now().UnixNano()
	defer db.ExecContext(ctx, "DELETE FROM public.audit_events WHERE event_id BETWEEN $1 AND $2", base, base+2)
	if _, err := db.ExecContext(ctx, `INSERT INTO public.audit_events (event_id,operator_code,event_type,source,trace_id,outcome,occurred_at,payload,deleted_at)
 SELECT $1::bigint+n, CASE WHEN n=1 THEN 'site-b' ELSE 'site-a' END, 'LOGIN','test',repeat('1',32),'SUCCESS',now(),
 '{"audit":{"actorId":"42","descriptionKey":"api.agentLogin"},"login":{"account":"alice"}}',CASE WHEN n=2 THEN now() END FROM generate_series(0,2) n`, base); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO public.api_events (event_id,operator_code,event_type,trace_id,outcome,occurred_at,actor_id,account)
 SELECT event_id,operator_code,event_type,trace_id,outcome,occurred_at,'42','alice' FROM public.audit_events WHERE event_id BETWEEN $1 AND $2`, base, base+2); err != nil {
		t.Fatal(err)
	}
	page, err := (Postgres{DB: db}).List(ctx, Filter{Page: 1, Size: 10, SiteCode: "site-a", EventType: "LOGIN", Account: "alice", ActorID: "42"})
	if err != nil || len(page.Items) != 1 || page.Items[0].EventID != base || page.Items[0].DescriptionKey != "api.agentLogin" {
		t.Fatalf("unexpected result: %+v, %v", page, err)
	}
}
