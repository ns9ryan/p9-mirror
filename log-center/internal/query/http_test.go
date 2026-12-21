package query

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/rest/router"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const largeID int64 = 9223372036854775807

type fakeStore struct {
	list func(Filter) (Page, error)
	get  func(int64, string) (Event, error)
}

func (f fakeStore) List(_ context.Context, q Filter) (Page, error) { return f.list(q) }
func (f fakeStore) Get(_ context.Context, id int64, code string) (Event, error) {
	return f.get(id, code)
}

func testClaims(r *http.Request) (*Claims, error) {
	switch r.Header.Get("Authorization") {
	case "Bearer operator":
		return &Claims{Realm: "OPERATOR", SiteCode: "site-a"}, nil
	case "Bearer platform":
		return &Claims{Realm: "PLATFORM"}, nil
	case "Bearer denied":
		return nil, status.Error(codes.PermissionDenied, "denied")
	default:
		return nil, status.Error(codes.Unauthenticated, "invalid test identity")
	}
}

func TestAuditRoutesEnforceSiteAndReturnStringID(t *testing.T) {
	var query Filter
	var getSite string
	h := Handler{ResolveClaims: testClaims, Store: fakeStore{
		list: func(f Filter) (Page, error) {
			query = f
			return Page{Items: []Event{{EventID: largeID}}, Page: f.Page, PageSize: f.Size}, nil
		},
		get: func(id int64, site string) (Event, error) {
			getSite = site
			if site == "site-a" {
				return Event{}, ErrNotFound
			}
			return Event{EventID: id, SiteCode: "site-b"}, nil
		},
	}}
	r := router.NewRouter()
	if err := r.Handle(http.MethodGet, "/events", http.HandlerFunc(h.QueryEvents)); err != nil {
		t.Fatal(err)
	}
	if err := r.Handle(http.MethodGet, "/events/:eventId", http.HandlerFunc(h.GetEvent)); err != nil {
		t.Fatal(err)
	}
	const operator, platform, noScope, forged = "operator", "platform", "denied", "forged"
	for _, c := range []struct {
		path, token string
		status      int
	}{
		{"/events", "", 401},
		{"/events", forged, 401},
		{"/events", noScope, 403},
		{"/events?siteCode=site-b", operator, 403},
		{"/events?siteCode=site-b&siteCode=site-a", operator, 403},
		{"/events/9223372036854775807?siteCode=site-b", operator, 403},
		{"/events/9223372036854775807", operator, 404},
		{"/events/9223372036854775807?siteCode=site-b", platform, 200},
		{"/events?eventId=9223372036854775807&from=2024-01-01T00:00:00Z&to=2024-01-02T00:00:00Z&traceId=11223344556677889900aabbccddeeff&actorId=user-17&targetId=member-2&status=FAILED&page=2&pageSize=3", operator, 200},
		{"/events?pageSize=101", operator, 400},
		{"/events/9223372036854775808", platform, 400},
	} {
		req := httptest.NewRequest(http.MethodGet, c.path, nil)
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != c.status {
			t.Errorf("%s: got %d, want %d (%s)", c.path, rec.Code, c.status, rec.Body.String())
		}
		if rec.Code == 200 && !strings.Contains(rec.Body.String(), `"eventId":"9223372036854775807"`) {
			t.Errorf("expected string eventId in %s", rec.Body.String())
		}
	}
	if query.SiteCode != "site-a" || query.ActorID != "user-17" || query.TargetID != "member-2" ||
		query.Status != "FAILED" || query.TraceID == "" || query.EventID != largeID || query.Page != 2 || query.Size != 3 ||
		query.To.Sub(query.From) != 24*time.Hour || getSite != "site-b" {
		t.Fatalf("unexpected query %+v or site %q", query, getSite)
	}
}

func TestSitePredicateAlwaysBound(t *testing.T) {
	clause, args := where(Filter{SiteCode: "site-a", EventID: largeID, ActorID: "actor", TargetID: "member"})
	if !strings.Contains(clause, "operator_code = ?") || !strings.Contains(clause, "event_id = ?") ||
		len(args) != 4 || args[0] != "site-a" || args[3] != largeID {
		t.Fatalf("unexpected query %s with %v", clause, args)
	}
}

func TestQuerySnapshotFieldNames(t *testing.T) {
	page := Page{Items: []Event{{
		SiteCode:       "OP_D4C8CD",
		Source:         "operator-crm",
		FailReason:     "member.invalidParam",
		BeforeSnapshot: json.RawMessage(`{"value":1}`),
		AfterSnapshot:  json.RawMessage(`{"value":2}`),
	}}}
	roundTrip := FromListEventsResponse(ToListEventsResponse(page))
	event := roundTrip.Items[0]
	if event.FailReason != "member.invalidParam" {
		t.Fatalf("audit failure reason was lost: %+v", event)
	}
	jsonBody, err := json.Marshal(roundTrip)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(jsonBody), `"before_snapshot":{"value":1},"after_snapshot":{"value":2}`) {
		t.Fatalf("unexpected snapshot fields: %s", jsonBody)
	}
	if !strings.Contains(string(jsonBody), `"operatorCode":"OP_D4C8CD"`) ||
		!strings.Contains(string(jsonBody), `"service":"operator-crm"`) ||
		strings.Contains(string(jsonBody), `"siteCode":`) || strings.Contains(string(jsonBody), `"source":`) {
		t.Fatalf("unexpected audit response field names: %s", jsonBody)
	}
}
