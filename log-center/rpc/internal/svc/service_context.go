package svc

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/log-center/internal/ingest"
	"oa.98ent.com/p9/log-center/internal/query"
	"oa.98ent.com/p9/log-center/internal/query/mongostore"
	"oa.98ent.com/p9/log-center/rpc/internal/config"
	"oa.98ent.com/p9/log-center/rpc/internal/event"
	"oa.98ent.com/p9/log-center/rpc/internal/report"
)

type ServiceContext struct {
	Config       config.Config
	Events       *event.Builder
	reporting    *report.Service
	ingest       *ingestRuntime
	AuditEvents  query.EventLister
	AuditLookup  query.EventLister
	AuditSummary *mongostore.Store
	mongo        *ingest.MongoEventStore
}

func NewServiceContext(c config.Config, dorisDSN, mongoURI string) (*ServiceContext, error) {
	if c.Reporting.Enabled && strings.TrimSpace(dorisDSN) == "" {
		return nil, errors.New("Log Center etcd credentials require doris_dsn")
	}
	if err := c.Ingest.Validate(c.Reporting.Enabled); err != nil {
		return nil, err
	}
	if (c.Reporting.Enabled || c.AuditQuery.Enabled) && (strings.TrimSpace(mongoURI) == "" || strings.TrimSpace(c.Ingest.MongoDatabase) == "") {
		return nil, errors.New("audit service requires mongo_uri or Ingest.MongoURI and Ingest.MongoDatabase")
	}
	events, err := event.NewBuilder(c.EventNodeID)
	if err != nil {
		return nil, err
	}
	ctx := &ServiceContext{Config: c, Events: events}
	if c.Reporting.Enabled || c.AuditQuery.Enabled {
		if err := ctx.openMongo(mongoURI); err != nil {
			_ = ctx.Close()
			return nil, err
		}
	}
	if !c.Reporting.Enabled {
		return ctx, nil
	}
	if err := ctx.openIngest(dorisDSN); err != nil {
		_ = ctx.Close()
		return nil, err
	}
	return ctx, nil
}

func (s *ServiceContext) Reporting() (*report.Service, error) {
	if s.reporting == nil {
		return nil, status.Error(codes.Unavailable, "event reporting is disabled")
	}
	return s.reporting, nil
}

func (s *ServiceContext) openMongo(mongoURI string) error {
	c := s.Config
	timeout := c.Ingest.OperationTimeout
	if c.AuditQuery.Enabled {
		timeout = max(timeout, c.AuditQuery.StartupCheckTimeout)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	store, err := ingest.OpenMongoEventStore(ctx, mongoURI, c.Ingest.MongoDatabase, c.Ingest.MongoPoolSettings())
	if err != nil {
		return err
	}
	s.mongo = store
	if c.AuditQuery.Enabled {
		if err := store.PrepareAuditQuery(ctx); err != nil {
			return errors.New("cannot prepare MongoDB audit query fields")
		}
		audit := mongostore.Store{Events: store.Database().Collection("audit_events")}
		s.AuditEvents = query.AuditList{Store: audit}
		s.AuditLookup = audit
		s.AuditSummary = &audit
	}
	return nil
}
func (s *ServiceContext) Close() error {
	var err error
	if s.ingest != nil {
		err = s.ingest.close()
	}
	if s.mongo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), s.Config.Ingest.ShutdownTimeout)
		defer cancel()
		err = errors.Join(err, s.mongo.Close(ctx))
	}
	return err
}
