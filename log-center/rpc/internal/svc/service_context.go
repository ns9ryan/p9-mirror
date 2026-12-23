// 本文件负责 RPC 服务的依赖装配和资源关闭。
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

// NewServiceContext 组装 RPC 所需的查询和上报依赖。
func NewServiceContext(c config.Config) (*ServiceContext, error) {
	if err := c.ValidateAuth(); err != nil {
		return nil, err
	}
	// 查询直接读取 MongoDB，仅启用上报时才需要 Doris 补写连接。
	if c.Reporting.Enabled && strings.TrimSpace(c.Ingest.Doris.DSN) == "" {
		return nil, errors.New("reporting requires Ingest.Doris.DSN")
	}
	if err := c.Ingest.Validate(c.Reporting.Enabled); err != nil {
		return nil, err
	}
	if (c.Reporting.Enabled || c.AuditQuery.Enabled) && (strings.TrimSpace(c.Ingest.MongoDB.URI) == "" || strings.TrimSpace(c.Ingest.MongoDB.Database) == "") {
		return nil, errors.New("audit service requires Ingest.MongoDB.URI and Ingest.MongoDB.Database")
	}
	events, err := event.NewBuilder(c.EventNodeID)
	if err != nil {
		return nil, err
	}
	ctx := &ServiceContext{Config: c, Events: events}
	if c.Reporting.Enabled || c.AuditQuery.Enabled {
		if err := ctx.openMongo(); err != nil {
			_ = ctx.Close()
			return nil, err
		}
	}
	if !c.Reporting.Enabled {
		return ctx, nil
	}
	if err := ctx.openIngest(); err != nil {
		_ = ctx.Close()
		return nil, err
	}
	return ctx, nil
}

// Reporting 返回已经启用的审计上报服务。
func (s *ServiceContext) Reporting() (*report.Service, error) {
	if s.reporting == nil {
		return nil, status.Error(codes.Unavailable, "event reporting is disabled")
	}
	return s.reporting, nil
}

// openMongo 连接 MongoDB 并按配置装配审计查询。
func (s *ServiceContext) openMongo() error {
	c := s.Config
	timeout := c.Ingest.OperationTimeout
	if c.AuditQuery.Enabled {
		timeout = max(timeout, c.AuditQuery.StartupCheckTimeout)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	store, err := ingest.OpenMongoEventStore(ctx, c.Ingest.MongoDB.ClientOptions(), c.Ingest.MongoDB.Database, c.Ingest.MongoDB.PoolSettings())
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

// Close 停止摄取和补写，再关闭共享的 MongoDB 连接。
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
