// 本文件负责 RPC 启动入口和运行时装配。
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

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

var configFile = flag.String("f", "rpc/etc/log_center.yaml", "the config file")

// main 加载配置和凭据后启动 Log Center RPC，并在退出时关闭服务资源。
func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c, conf.UseEnv())
	c.Prometheus.Host = ""
	c.DevServer.EnableMetrics = false
	c.Middlewares.Prometheus = false

	authorize, err := server.ReportingScope(c.Reporters, c.Reporting.Enabled)
	logx.Must(err)
	queryAccess := server.QueryAccess(c.AuditQuery.Enabled)
	ctx, err := svc.NewServiceContext(c)
	logx.Must(err)
	defer func() {
		if err := ctx.Close(); err != nil {
			logx.Errorf("close Log Center resources: %v", err)
		}
	}()

	// 上报请求可能含有尚未脱敏的凭据，禁止中间件记录请求正文。
	c.Middlewares.StatConf.IgnoreContentMethods = append(c.Middlewares.StatConf.IgnoreContentMethods,
		logcenter.LogCenter_ReserveEventIds_FullMethodName,
		logcenter.LogCenter_ReportEvent_FullMethodName,
		logcenter.LogCenter_BatchReportEvents_FullMethodName,
		logcenter.LogCenter_ListEvents_FullMethodName,
		logcenter.LogCenter_GetEvent_FullMethodName,
	)
	// Windows 下由本进程监听中断信号，补充 go-zero 的优雅停机逻辑。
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
