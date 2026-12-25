package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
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

	if err := run(c); err != nil {
		log.Fatal(err)
	}
}

// run 启动游戏订单 RPC 并管理服务资源
func run(c config.Config) (err error) {
	// 监听初始化期间的关闭信号
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 初始化服务上下文
	svcCtx, err := svc.NewServiceContext(ctx, c)
	if err != nil {
		return err
	}

	// 先释放业务资源, 最后由 RPC Server 关闭日志
	var server *zrpc.RpcServer
	defer func() {
		err = errors.Join(err, svcCtx.Close())

		if server != nil {
			server.Stop()
		}
	}()

	// 创建 RPC Server 并注册服务
	server, err = zrpc.NewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		// 健康检查服务
		gameorderrpc.RegisterPingServer(grpcServer, pingServer.NewPingServer(svcCtx))

		// 游戏订单服务
		gameorderrpc.RegisterGameOrderServer(grpcServer, gameOrderServer.NewGameOrderServer(svcCtx))

		// 开发和测试环境开启 gRPC 反射
		if c.IsDebug() {
			reflection.Register(grpcServer)
		}
	})
	if err != nil {
		return fmt.Errorf("create game order RPC server: %w", err)
	}

	// 启动完成后由 go-zero 管理 RPC 关闭流程
	if err := ctx.Err(); err != nil {
		return err
	}
	stop()

	logx.Infof("starting game order RPC server at %s", c.ListenOn)
	server.Start()

	return nil
}
