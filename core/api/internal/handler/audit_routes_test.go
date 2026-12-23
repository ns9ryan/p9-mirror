package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/router"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/core/api/internal/config"
	"oa.98ent.com/p9/core/api/internal/svc"
	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"
)

type auditQueryStub struct {
	pb.LogCenterClient
	list   *pb.ListEventsRequest
	detail *pb.GetEventRequest
	md     metadata.MD
}

func (s *auditQueryStub) ListEvents(ctx context.Context, req *pb.ListEventsRequest, _ ...grpc.CallOption) (*pb.ListEventsResponse, error) {
	s.md, _ = metadata.FromOutgoingContext(ctx)
	s.list = req
	return &pb.ListEventsResponse{}, nil
}

func (s *auditQueryStub) GetEvent(ctx context.Context, req *pb.GetEventRequest, _ ...grpc.CallOption) (*pb.AuditEvent, error) {
	s.md, _ = metadata.FromOutgoingContext(ctx)
	s.detail = req
	return &pb.AuditEvent{EventId: req.GetEventId()}, nil
}

func TestAuditRoutesUseAuthenticatedScope(t *testing.T) {
	for _, tc := range []struct {
		name, mode, realm, site string
		claims                  ctxdata.Claims
	}{
		{"platform", "off", "PLATFORM", "", ctxdata.Claims{UserID: 1, IsPlatform: true}},
		{"operator", "on", "OPERATOR", "site-a", ctxdata.Claims{UserID: 1, OperatorCode: "site-a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := &auditQueryStub{}
			authorized := false
			s := &svc.ServiceContext{
				Config:     config.Config{PartnerMode: tc.mode},
				AuditQuery: sdk.NewQueryClient(rpc),
				Jwt: func(next http.HandlerFunc) http.HandlerFunc {
					return func(w http.ResponseWriter, r *http.Request) {
						if r.Header.Get("Authorization") == "" {
							w.WriteHeader(http.StatusUnauthorized)
							return
						}
						ctx := metadata.AppendToOutgoingContext(r.Context(), "authorization", "user-token")
						next(w, r.WithContext(ctxdata.WithClaims(ctx, &tc.claims)))
					}
				},
				Authority: func(next http.HandlerFunc) http.HandlerFunc {
					return func(w http.ResponseWriter, r *http.Request) {
						if !authorized {
							w.WriteHeader(http.StatusForbidden)
							return
						}
						next(w, r)
					}
				},
			}
			server := rest.MustNewServer(rest.RestConf{})
			RegisterAuditRoutes(server, s)
			mux := router.NewRouter()
			for _, route := range server.Routes() {
				if err := mux.Handle(route.Method, route.Path, route.Handler); err != nil {
					t.Fatal(err)
				}
			}

			call := func(path string, auth bool, want int) {
				t.Helper()
				r := httptest.NewRequest(http.MethodGet, path, nil)
				if auth {
					r.Header.Set("Authorization", "Bearer user-token")
				}
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("%s: status %d, want %d (%s)", path, w.Code, want, w.Body.String())
				}
				if want == http.StatusOK && (w.Header().Get("Cache-Control") != "no-store" || len(rpc.md) != 0) {
					t.Fatal("query must prevent caching and strip user metadata from the outgoing RPC")
				}
			}
			list := "/core/log/audit/events?operatorCode=site-a"
			detail := "/core/log/audit/events/123?operatorCode=site-a"
			for _, path := range []string{list, detail} {
				call(path, false, http.StatusUnauthorized)
				call(path, true, http.StatusForbidden)
			}
			if rpc.list != nil || rpc.detail != nil {
				t.Fatal("unauthorized request reached log RPC")
			}
			authorized = true
			call(list, true, http.StatusOK)
			call(detail, true, http.StatusOK)
			if rpc.list.GetCallerRealm() != tc.realm || rpc.list.GetCallerSiteCode() != tc.site || rpc.list.GetFilters()["operatorCode"] != "site-a" {
				t.Fatalf("list request: %v", rpc.list)
			}
			if rpc.detail.GetCallerRealm() != tc.realm || rpc.detail.GetCallerSiteCode() != tc.site || rpc.detail.GetEventId() != 123 || rpc.detail.GetSiteCode() != "site-a" {
				t.Fatalf("detail request: %v", rpc.detail)
			}
			call("/core/log/audit/events/123?siteCode=site-a", true, http.StatusOK)
			call(detail+"&siteCode=site-b", true, http.StatusBadRequest)
		})
	}
}
