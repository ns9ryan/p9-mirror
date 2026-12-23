package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"

	"oa.98ent.com/p9/node-agent/internal/config"
	"oa.98ent.com/p9/node-agent/internal/svc"
	"oa.98ent.com/p9/node-agent/internal/websocket"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
)

var configFile = flag.String("f", "etc/node_agent.yaml", "the config file")

func main() {
	// 解析启动参数
	flag.Parse()

	// 加载服务配置
	var c config.Config
	conf.MustLoad(*configFile, &c)

	// 创建服务上下文
	svcCtx := svc.NewServiceContext(c)

	// 监听服务停止信号
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 通知客户端独立后台运行；失败只重连通知入口，退出时取消并等待后台结束。
	maintenanceWake := make(chan struct{}, 1)     // 通知接收与维护后台共用本进程信号，计划保存在分站base。
	svcCtx.Task.MaintenanceWake = maintenanceWake // 原任务保存成功后通知执行后台。
	stopNotices := websocket.StartNotices(ctx, c, svcCtx.NoticeRpc)
	defer stopNotices()
	// 新维护后台按配置启用，退出取消在途RPC并等待；不阻止原节点连接。
	stopMaintenance := websocket.StartMaintenance(ctx, c, websocket.MaintenanceServices{
		Base:     svcCtx.MaintenanceBaseRpc,
		Core:     svcCtx.MaintenanceRpc,
		Messages: svcCtx.NoticeRpc,
	}, maintenanceWake)
	defer stopMaintenance()

	// 启动WebSocket连接
	err := svcCtx.WebSocket.Run(ctx)
	if err != nil && ctx.Err() == nil {
		logx.Must(err)
	}
}
