package query

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"oa.98ent.com/p9/log-center/internal/ingest"
	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"github.com/zeromicro/go-zero/rest/router"
)

func TestQueryDorisHTTP(t *testing.T) {
	dsn := os.Getenv("LOG_CENTER_TEST_DORIS_DSN")
	if dsn == "" {
		t.Skip("set LOG_CENTER_TEST_DORIS_DSN to an isolated ns9_statistics database with migrations 001, 006 and 007 applied")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := ingest.OpenDoris(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ddl, err := db.DDL(3, 1)
	if err != nil {
		t.Fatal(err)
	}
	result, err := db.QueryContext(ctx, ddl)
	if err != nil {
		t.Fatal(err)
	}
	result.Close()
	ddl, err = db.DetailsDDL(3, 1)
	if err != nil {
		t.Fatal(err)
	}
	result, err = db.QueryContext(ctx, ddl)
	if err != nil {
		t.Fatal(err)
	}
	result.Close()
	base := time.Now().UnixNano()/100*100 + 20
	eventID := strconv.FormatInt(base, 10)
	payload := `{"audit":{"realm":"OPERATOR","actorId":"user-a","actionKey":"member.disable","target":{"type":"member","id":"member-88"},"durationMs":123}}`
	traceID := fmt.Sprintf("%032x", base)
	result, err = db.QueryContext(ctx, `INSERT INTO audit_events (event_id,operator_code,event_time,event_type,source,trace_id,outcome,payload)
	VALUES (?, 'site-a', '2025-01-01 03:04:05.678', 'BEHAVIOR', 'fixture', ?, 'FAILED', ?),
	       (?, 'site-b', '2025-01-01 03:04:05.679', 'OPERATION', 'fixture', ?, 'FAILED', ?)`, base, traceID, payload, base+1, traceID, payload)
	if err != nil {
		t.Fatal(err)
	}
	result.Close()

	summarySite := fmt.Sprintf("summary-%d", base)
	result, err = db.QueryContext(ctx, `INSERT INTO api_events (event_id,operator_code,event_time,event_type,trace_id,outcome,action_key)
 VALUES (?, ?, '2025-01-01 03:04:05.678', 'BEHAVIOR', ?, 'FAILED', 'member.disable'),
        (?, 'site-b', '2025-01-01 03:04:05.679', 'BEHAVIOR', ?, 'FAILED', 'member.change')`, base, summarySite, traceID, base+1, traceID)
	if err != nil {
		t.Fatal(err)
	}
	result.Close()
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	summary, err := (Doris{DB: db}).Summarize(ctx, summarySite, from, from.Add(24*time.Hour), pb.AuditSummaryKind_BEHAVIOR_BY_ACTION)
	if err != nil || len(summary.GetBuckets()) != 1 || summary.Buckets[0].Key != "member.disable" || summary.Buckets[0].Count != 1 {
		t.Fatalf("unexpected summary: %v, %v", summary, err)
	}
	h := Handler{Store: Doris{DB: db}, ResolveClaims: testClaims}
	router := router.NewRouter()
	if err := router.Handle(http.MethodGet, "/events", http.HandlerFunc(h.QueryEvents)); err != nil {
		t.Fatal(err)
	}
	if err := router.Handle(http.MethodGet, "/events/:eventId", http.HandlerFunc(h.GetEvent)); err != nil {
		t.Fatal(err)
	}
	do := func(token, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	const operator, platform = "operator", "platform"
	for {
		rec := do(operator, "/events/"+eventID)
		if rec.Code == 200 {
			break
		}
		if rec.Code != 404 || ctx.Err() != nil {
			t.Fatalf("get %d %s", rec.Code, rec.Body.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
	rec := do(operator, "/events?eventType=BEHAVIOR&eventId="+eventID+"&actorId=user-a&targetId=member-88&status=FAILED&traceId="+traceID+"&from=2025-01-01T03:04:05.678Z&to=2025-01-01T03:04:05.679Z&pageSize=1")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"eventId":"`+eventID+`"`) ||
		!strings.Contains(rec.Body.String(), "禁用会员") || !strings.Contains(rec.Body.String(), `"hasMore":false`) {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	path := "/events/" + strconv.FormatInt(base+1, 10)
	if rec := do(operator, path); rec.Code != 404 {
		t.Fatalf("cross-site detail %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(platform, path); rec.Code != 200 {
		t.Fatalf("platform detail %d %s", rec.Code, rec.Body.String())
	}
	for page, want := range []struct {
		site string
		more string
	}{{"site-b", "true"}, {"site-a", "false"}} {
		rec := do(platform, fmt.Sprintf("/events?traceId=%s&pageSize=1&page=%d", traceID, page+1))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"operatorCode":"`+want.site+`"`) ||
			!strings.Contains(rec.Body.String(), `"hasMore":`+want.more) {
			t.Fatalf("page %d: %d %s", page+1, rec.Code, rec.Body.String())
		}
	}
}
