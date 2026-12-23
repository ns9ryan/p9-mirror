package main

import (
	"context"
	"flag"
	"fmt"

	"oa.98ent.com/p9/platform-operator/rpc/internal/config"
	"oa.98ent.com/p9/platform-operator/rpc/internal/dispatchws"
	agentlineallocationserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/agentlineallocationservice"
	basicresourceallocationserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/basicresourceallocationservice"
	languageallocationserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/languageallocationservice"
	maintenanceserver "oa.98ent.com/p9/platform-operator/rpc/internal/server/maintenanceservice"
	operatoradminserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/operatoradminservice"
	operatordomainserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/operatordomainservice"
	operatornodeserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/operatornodeservice"
	operatorprofileserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/operatorprofileservice"
	operatorserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/operatorservice"
	pingserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/pingservice"
	regionallocationserviceServer "oa.98ent.com/p9/platform-operator/rpc/internal/server/regionallocationservice"
	"oa.98ent.com/p9/platform-operator/rpc/internal/svc"
	"oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

var configFile = flag.String("f", "etc/platform_operator.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	ctx := svc.NewServiceContext(c)
	defer ctx.DB.Close()

	// 执行数据库自动迁移
	ctx.MustMigrate()

	s := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		platformoperatorrpc.RegisterMaintenanceServiceServer(grpcServer, maintenanceserver.NewMaintenanceServiceServer(ctx)) // 本站维护计划及日志。

		// Ping 服务
		platformoperatorrpc.RegisterPingServiceServer(grpcServer, pingserviceServer.NewPingServiceServer(ctx))

		// 分站服务
		platformoperatorrpc.RegisterOperatorServiceServer(grpcServer, operatorserviceServer.NewOperatorServiceServer(ctx))

		// 分站部署节点服务
		platformoperatorrpc.RegisterOperatorNodeServiceServer(grpcServer, operatornodeserviceServer.NewOperatorNodeServiceServer(ctx))

		// 分站档案服务
		platformoperatorrpc.RegisterOperatorProfileServiceServer(grpcServer, operatorprofileserviceServer.NewOperatorProfileServiceServer(ctx))

		// 分站域名服务
		platformoperatorrpc.RegisterOperatorDomainServiceServer(grpcServer, operatordomainserviceServer.NewOperatorDomainServiceServer(ctx))

		// 分站管理员服务
		platformoperatorrpc.RegisterOperatorAdminServiceServer(grpcServer, operatoradminserviceServer.NewOperatorAdminServiceServer(ctx))

		// 分站基础资源分配服务
		platformoperatorrpc.RegisterBasicResourceAllocationServiceServer(grpcServer, basicresourceallocationserviceServer.NewBasicResourceAllocationServiceServer(ctx))

		// 分站语言分配服务
		platformoperatorrpc.RegisterLanguageAllocationServiceServer(grpcServer, languageallocationserviceServer.NewLanguageAllocationServiceServer(ctx))

		// 分站经营地区分配服务
		platformoperatorrpc.RegisterRegionAllocationServiceServer(grpcServer, regionallocationserviceServer.NewRegionAllocationServiceServer(ctx))

		// 分站代理子线路分配服务
		platformoperatorrpc.RegisterAgentLineAllocationServiceServer(grpcServer, agentlineallocationserviceServer.NewAgentLineAllocationServiceServer(ctx))

		// 开发和测试环境额外开启服务反射
		if c.Mode == service.DevMode || c.Mode == service.TestMode {
			reflection.Register(grpcServer)
		}
	})
	defer s.Stop()

	// 独立 WS 仅在启用时后台连接；供新增任务调用使用，原 gRPC 调用保持不变。
	if c.DispatchWS.Enabled {
		// 只验证并构造本人新增WS客户端，真正网络连接在下方后台Run中进行。
		client, err := dispatchws.NewClient(c.DispatchWS)
		if err != nil {
			logx.Errorw("调度 WS 配置无效，连接未启用", logx.Field("error", err))
		} else {
			ctx.DispatchWS = client // 供 Logic 调用 SubmitTask，复用当前连接。
			wsCtx, stopWS := context.WithCancel(context.Background())
			defer stopWS()
			go client.Run(wsCtx) // 后台限次重连；退出时随上下文取消，不增加原RPC的依赖等待。
		}
	}

	stopMaintenance := ctx.StartMaintenance() // 复用已配置的WS，离线不阻止原RPC启动。
	defer stopMaintenance()

	fmt.Printf("Starting rpc server at %s...\n", c.ListenOn)
	s.Start()
}
