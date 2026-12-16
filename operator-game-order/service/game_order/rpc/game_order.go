package main

import (
	"flag"
	"fmt"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/config"
	gameOrderServer "oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/server/gameorder"
	pingServer "oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/server/ping"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/pb/gameorderrpc"
)

var configFile = flag.String("f", "etc/game_order.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	// 初始化服务上下文
	svcCtx, err := svc.NewServiceContext(c)
	logx.Must(err)

	var s *zrpc.RpcServer

	// 释放服务资源, 最后关闭日志
	defer func() {
		if err := svcCtx.Close(); err != nil {
			logx.Errorf("close game order service context: %v", err)
		}

		if s != nil {
			s.Stop()
		}
	}()

	s = zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		// 健康检查服务
		gameorderrpc.RegisterPingServer(grpcServer, pingServer.NewPingServer(svcCtx))

		// 游戏订单服务
		gameorderrpc.RegisterGameOrderServer(grpcServer, gameOrderServer.NewGameOrderServer(svcCtx))

		if c.Mode == service.DevMode || c.Mode == service.TestMode {
			reflection.Register(grpcServer)
		}
	})

	fmt.Printf("Starting rpc server at %s...\n", c.ListenOn)
	s.Start()
}
