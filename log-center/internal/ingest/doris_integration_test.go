package ingest

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDorisVersionAndBehavior(t *testing.T) {
	for _, version := range []string{"doris version doris-4.1.0-rc03-5960d4cea0e", "doris-3.1.2", "doris-2.1.8"} {
		if err := checkDorisVersion(version); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []string{"5.7.99", "doris-2.1.7", "MySQL 8.0.36"} {
		if err := checkDorisVersion(version); err == nil {
			t.Errorf("accepted %q", version)
		}
	}
	message := testMessage(1, "BEHAVIOR", 1)
	message.Value = append(message.Value[:len(message.Value)-1], []byte(`,"siteCode":"site-a"}`)...)
	r, keep, err := decode(message)
	if err != nil || !keep || r.SiteCode != "site-a" {
		t.Fatalf("Doris decode = %v, %v", keep, err)
	}

}

func TestDorisBatchReplayAndMonthlyPartitions(t *testing.T) {
	dsn := os.Getenv("LOG_CENTER_TEST_DORIS_DSN")
	if dsn == "" {
		t.Skip("set LOG_CENTER_TEST_DORIS_DSN to an isolated ns9_statistics database with migrations 001, 006, 007 and 008 applied")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	store, err := OpenDoris(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	t.Logf("testing %s", store.Version)

	const buckets = 3
	ddl, err := store.DDL(buckets, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, ddl); err != nil {
		t.Fatalf("create audit_events: %v", err)
	}
	detailDDL, err := store.DetailsDDL(buckets, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, detailDDL); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UnixNano()/100*100 + 10
	first, _, err := decode(testMessage(base, "OPERATION", 1))
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := decode(testMessage(base+1, "LOGIN", 2))
	if err != nil {
		t.Fatal(err)
	}
	third, _, err := decode(testMessage(base+2, "BEHAVIOR", 3))
	if err != nil {
		t.Fatal(err)
	}
	monthStart := time.Date(2024, 11, 1, 0, 0, 0, 0, time.UTC)
	first.OccurredAt = monthStart.Add(-time.Millisecond)
	second.OccurredAt = monthStart
	third.OccurredAt = monthStart.AddDate(0, 0, 1)
	first.SiteCode, second.SiteCode, third.SiteCode = "site-a", "site-b", "site-a"
	first.BeforeSnapshot = []byte(`{"note":"two  spaces\nO'Reilly \\ path"}`)
	input := []row{first, second, third, first}
	for range 2 {
		if err := store.writeBatch(ctx, input); err != nil {
			t.Fatalf("batch insert: %v", err)
		}
	}

	for {
		var count int
		err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM audit_events WHERE event_id BETWEEN ? AND ?", base, base+2).Scan(&count)
		if err != nil {
			t.Fatal(err)
		}
		if count == 3 {
			break
		}
		if count > 3 || ctx.Err() != nil {
			t.Fatalf("expected 3 unique rows, got %d", count)
		}
		wait(ctx, 200*time.Millisecond)
	}
	var detailCount int
	if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM api_events WHERE event_id BETWEEN ? AND ?", base, base+2).Scan(&detailCount); err != nil || detailCount != 3 {
		t.Fatalf("expected 3 unique API event rows, got %d: %v", detailCount, err)
	}
	var before, site, menu, module, action string
	if err := store.db.QueryRowContext(ctx, "SELECT before_snapshot, operator_code, menu_code, module_code, action_key FROM audit_events WHERE event_id=?", base).
		Scan(&before, &site, &menu, &module, &action); err != nil || before != string(first.BeforeSnapshot) {
		t.Fatalf("snapshot round trip = %q: %v", before, err)
	}
	if site != "site-a" || menu != "MemberManageList" || module != "MemberManage" || action != "member.create" {
		t.Fatalf("unexpected Doris classification %q %q %q %q", site, menu, module, action)
	}
	for _, month := range []string{"20241001", "20241101"} {
		partition := "p" + month + "000000"
		result, err := store.db.QueryContext(ctx, "SHOW PARTITIONS FROM audit_events WHERE PartitionName = ?", partition)
		if err != nil {
			t.Fatal(err)
		}
		columns, err := result.Columns()
		if err != nil || !result.Next() {
			result.Close()
			t.Fatalf("partition %s missing: %v", partition, err)
		}
		values := make([]any, len(columns))
		targets := make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := result.Scan(targets...); err != nil {
			result.Close()
			t.Fatal(err)
		}
		result.Close()
		metadata := map[string]string{}
		for i, name := range columns {
			switch value := values[i].(type) {
			case []byte:
				metadata[name] = string(value)
			default:
				metadata[name] = fmt.Sprint(value)
			}
		}
		intervalStart, err := time.Parse("20060102", month)
		if err != nil {
			t.Fatal(err)
		}
		bounds := metadata["Range"]
		keys := strings.ToLower(metadata["DistributionKey"])
		if metadata["Buckets"] != "3" || !strings.Contains(keys, "event_id") || !strings.Contains(keys, "operator_code") ||
			!strings.Contains(bounds, intervalStart.Format("2006-01-02")) ||
			!strings.Contains(bounds, intervalStart.AddDate(0, 1, 0).Format("2006-01-02")) {
			t.Fatalf("unexpected partition metadata: %v", metadata)
		}
		t.Logf("verified %s, bounds %s, distribution %s, buckets %s", partition, bounds, keys, metadata["Buckets"])
	}
}
