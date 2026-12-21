package query

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type listFunc func(context.Context, Filter) (Page, error)

func (f listFunc) List(ctx context.Context, filter Filter) (Page, error) {
	return f(ctx, filter)
}

func TestFallbackLister(t *testing.T) {
	pgError := errors.New("postgres unavailable")
	tests := []struct {
		name          string
		page          int
		postgres      map[int][]Event
		postgresError error
		wantID        int64
		wantCalls     []int
		wantDoris     bool
	}{
		{name: "postgres match", page: 1, postgres: map[int][]Event{1: {{EventID: 7}}}, wantID: 7, wantCalls: []int{1}},
		{name: "no matching events", page: 1, wantID: 8, wantCalls: []int{1}, wantDoris: true},
		{name: "page after postgres results", page: 2, postgres: map[int][]Event{1: {{EventID: 7}}}, wantCalls: []int{2, 1}},
		{name: "historical page", page: 2, wantID: 8, wantCalls: []int{2, 1}, wantDoris: true},
		{name: "postgres error", page: 1, postgresError: pgError, wantCalls: []int{1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			filter := Filter{Page: test.page, Size: 20, SiteCode: "site-a", EventType: "LOGIN", ActionKey: "core.login"}
			var calls []int
			var usedDoris bool
			lister := FallbackLister{
				Postgres: listFunc(func(_ context.Context, f Filter) (Page, error) {
					calls = append(calls, f.Page)
					want := filter
					if len(calls) == 2 {
						want.Page, want.Size = 1, 1
					}
					if f != want {
						t.Fatalf("postgres filter = %+v, want %+v", f, want)
					}
					return Page{Items: test.postgres[f.Page]}, test.postgresError
				}),
				Doris: listFunc(func(_ context.Context, f Filter) (Page, error) {
					usedDoris = true
					if f != filter {
						t.Fatalf("Doris filter = %+v, want %+v", f, filter)
					}
					return Page{Items: []Event{{EventID: 8}}}, nil
				}),
			}
			page, err := lister.List(context.Background(), filter)
			if err != test.postgresError || usedDoris != test.wantDoris || !reflect.DeepEqual(calls, test.wantCalls) {
				t.Fatalf("unexpected result: error=%v, Doris=%t, calls=%v", err, usedDoris, calls)
			}
			var id int64
			if len(page.Items) != 0 {
				id = page.Items[0].EventID
			}
			if id != test.wantID {
				t.Fatalf("event ID = %d, want %d", id, test.wantID)
			}
		})
	}
}

func TestParseScopedFilter(t *testing.T) {
	claims := &Claims{Realm: "OPERATOR", SiteCode: "site-a"}
	filters := map[string]string{
		"realm": "OPERATOR", "eventType": "LOGIN", "menuCode": "MemberManageList",
		"moduleCode": "MemberManage", "actionKey": "core.login",
		"from": "2026-11-01T00:00:00Z", "to": "2026-12-01T00:00:00Z",
	}
	filter, err := ParseScopedFilter(filters, claims)
	if err != nil || filter.SiteCode != "site-a" || filter.EventType != "LOGIN" ||
		filter.MenuCode != "MemberManageList" || filter.ModuleCode != "MemberManage" ||
		filter.ActionKey != "core.login" || filter.From.IsZero() || filter.To.IsZero() {
		t.Fatalf("filter = %+v, error = %v", filter, err)
	}
	filters["siteCode"] = "site-b"
	if _, err := ParseScopedFilter(filters, claims); err == nil {
		t.Fatal("expected cross-site query to be denied")
	}
	delete(filters, "siteCode")
	filters["operatorCode"] = "site-b"
	if _, err := ParseScopedFilter(filters, claims); err == nil {
		t.Fatal("expected cross-site operatorCode query to be denied")
	}
	filters["siteCode"] = "site-a"
	if _, err := ParseScopedFilter(filters, claims); err == nil {
		t.Fatal("expected conflicting operatorCode and siteCode to be rejected")
	}
	delete(filters, "siteCode")
	delete(filters, "operatorCode")
	filters["realm"] = "PLATFORM"
	if _, err := ParseScopedFilter(filters, claims); err == nil {
		t.Fatal("expected platform query to be denied")
	}
}

func TestAgentRealmFilterKeepsSiteScope(t *testing.T) {
	claims := &Claims{Realm: "OPERATOR", SiteCode: "site-a"}
	filters := map[string]string{"realm": "AGENT"}
	filter, err := ParseScopedFilter(filters, claims)
	if err != nil || filter.Realm != "AGENT" || filter.SiteCode != "site-a" {
		t.Fatalf("filter = %+v, error = %v", filter, err)
	}
	for _, postgres := range []bool{true, false} {
		clause, args := buildWhere(filter, postgres)
		if !strings.Contains(clause, "= 'AGENT'") || !strings.Contains(clause, "= 'OPERATOR'") ||
			!strings.Contains(clause, "actorType") || !strings.Contains(clause, "subjectType") ||
			!strings.Contains(clause, "operator_code = ?") || !reflect.DeepEqual(args, []any{"site-a"}) {
			t.Fatalf("postgres=%v: %s, %v", postgres, clause, args)
		}
	}
	filters["siteCode"] = "site-b"
	if _, err := ParseScopedFilter(filters, claims); err == nil {
		t.Fatal("expected cross-site agent query to be denied")
	}
}
