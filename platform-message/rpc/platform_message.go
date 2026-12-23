package main

import (
	"context"
	"flag"
	"fmt"

	"oa.98ent.com/p9/platform-message/rpc/internal/config"
	"oa.98ent.com/p9/platform-message/rpc/internal/dispatchws"
	"oa.98ent.com/p9/platform-message/rpc/internal/sender"
	noticeserviceServer "oa.98ent.com/p9/platform-message/rpc/internal/server/noticeservice"
	pingserviceServer "oa.98ent.com/p9/platform-message/rpc/internal/server/pingservice"
	"oa.98ent.com/p9/platform-message/rpc/internal/svc"
	"oa.98ent.com/p9/platform-message/rpc/pb/message"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

var configFile = flag.String("f", "etc/platform_message.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)
	ctx := svc.NewServiceContext(c)
	defer ctx.DB.Close() // 服务正常退出时关闭数据库连接池。
	ctx.MustMigrate()    // 通知表迁移成功后才启动 RPC。

	s := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		message.RegisterPingServiceServer(grpcServer, pingserviceServer.NewPingServiceServer(ctx))
		message.RegisterNoticeServiceServer(grpcServer, noticeserviceServer.NewNoticeServiceServer(ctx))

		if c.Mode == service.DevMode || c.Mode == service.TestMode {
			reflection.Register(grpcServer)
		}
	})
	defer s.Stop()

	// 可选的调度连接在后台运行；配置错误或调度离线只记录错误，不阻止 RPC 监听。
	if c.DispatchWS.Enabled {
		// 只校验并构造调度WS客户端；拨号和限次重连由下方后台Run执行。
		client, err := dispatchws.NewClient(c.DispatchWS)
		if err != nil {
			logx.Errorw("调度 WS 配置无效，连接未启用", logx.Field("error", err))
		} else {
			wsCtx, stopWS := context.WithCancel(context.Background())
			defer stopWS()
			go client.Run(wsCtx)
			if c.NoticeSender.Enabled {
				// 复用本服务数据库启动事件唤醒、到期处理和回执查询；不在此初始化业务通知或等待调度上线。
				go sender.NewSender(ctx.DB, client, ctx.NoticeWake).Run(wsCtx)
			}
		}
	} else if c.NoticeSender.Enabled {
		logx.Error("通知发送未启用：须同时开启 DispatchWS，已保存通知保持待发送")
	}

	fmt.Printf("Starting rpc server at %s...\n", c.ListenOn)
	s.Start()
}
