package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"time"

	"oa.98ent.com/p9/log-center/rpc/internal/config"
	"oa.98ent.com/p9/log-center/rpc/internal/server"
	"oa.98ent.com/p9/log-center/rpc/internal/svc"
	"oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/secretconfig"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

var configFile = flag.String("f", "rpc/etc/log_center.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c, conf.UseEnv())
	c.Prometheus.Host = ""
	c.DevServer.EnableMetrics = false
	c.Middlewares.Prometheus = false
	logx.Must(c.Ingest.Validate(c.Reporting.Enabled))
	secretsEtcd := c.SecretsEtcd
	if secretsEtcd.Key == "" {
		secretsEtcd.Key = c.SecretsEtcdKey
	}
	if len(secretsEtcd.Hosts) == 0 {
		secretsEtcd.Hosts = c.SecretsEtcdEndpoints
	}
	var credentials struct {
		SigningKey string                         `yaml:"signing_key"`
		Reporters  map[string]config.ReporterConf `yaml:"reporters"`
		MongoURI   string                         `yaml:"mongo_uri"`
		DorisDSN   string                         `yaml:"doris_dsn"`
	}
	logx.Must(secretconfig.Load(context.Background(), secretsEtcd, &credentials))
	c.Reporting.SigningKey, c.Reporters = credentials.SigningKey, credentials.Reporters
	authorize, err := server.ReportingScope(c.Reporters, c.Reporting.Enabled)
	logx.Must(err)
	queryAccess := server.QueryAccess(c.AuditQuery.Enabled)
	mongoURI := credentials.MongoURI
	if mongoURI == "" {
		mongoURI = c.Ingest.MongoURI
	}
	ctx, err := svc.NewServiceContext(c, credentials.DorisDSN, mongoURI)
	logx.Must(err)
	defer func() {
		if err := ctx.Close(); err != nil {
			logx.Errorf("close Log Center resources: %v", err)
		}
	}()

	// Report requests can contain credentials that have yet to be filtered.
	c.Middlewares.StatConf.IgnoreContentMethods = append(c.Middlewares.StatConf.IgnoreContentMethods,
		logcenter.LogCenter_ReserveEventIds_FullMethodName,
		logcenter.LogCenter_ReportEvent_FullMethodName,
		logcenter.LogCenter_BatchReportEvents_FullMethodName,
		logcenter.LogCenter_ListEvents_FullMethodName,
		logcenter.LogCenter_GetEvent_FullMethodName,
	)
	// On Windows go-zero does not install a signal-driven gRPC shutdown hook.
	var windowsShutdown context.Context
	if runtime.GOOS == "windows" {
		shutdown, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		windowsShutdown = shutdown
		defer stop()
	}
	s := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		logcenter.RegisterLogCenterServer(grpcServer, server.NewLogCenterServer(ctx))
		if windowsShutdown != nil {
			go func() {
				<-windowsShutdown.Done()
				grpcServer.GracefulStop()
			}()
		}

		if c.Mode == service.DevMode || c.Mode == service.TestMode {
			reflection.Register(grpcServer)
		}
	})
	s.AddUnaryInterceptors(authorize, queryAccess)
	if c.Reporting.Enabled {
		proc.SetTimeToForceQuit(c.Ingest.ShutdownTimeout + 5*time.Second)
	}
	defer s.Stop()

	fmt.Printf("Starting rpc server at %s...\n", c.ListenOn)
	s.Start()
}
