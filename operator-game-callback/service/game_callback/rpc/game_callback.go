package main

import (
	"flag"
	"fmt"

	"oa.98ent.com/p9/operator-game-callback/service/game_callback/rpc/internal/config"
	pingServer "oa.98ent.com/p9/operator-game-callback/service/game_callback/rpc/internal/server/ping"
	"oa.98ent.com/p9/operator-game-callback/service/game_callback/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game-callback/service/game_callback/rpc/pb/gamecallbackrpc"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

var configFile = flag.String("f", "etc/game_callback.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)
	ctx := svc.NewServiceContext(c)

	s := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		gamecallbackrpc.RegisterPingServer(grpcServer, pingServer.NewPingServer(ctx))

		if c.Mode == service.DevMode || c.Mode == service.TestMode {
			reflection.Register(grpcServer)
		}
	})
	defer s.Stop()

	fmt.Printf("Starting rpc server at %s...\n", c.ListenOn)
	s.Start()
}
