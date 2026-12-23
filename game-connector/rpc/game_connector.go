// Command game_connector_rpc is the gateway's gRPC service: hq-bo's catalog pulls and
// game-user-service's game launch. The REST side (callbacks, player routes, back office, sweepers) is the
// api binary (../api).
//
// Config: the yaml (-f) holds the listener and where etcd is; everything else is in etcd (pkg/config) or, for
// vendor credentials, the database (pkg/core/vendorcfg).
package main

import (
	"flag"
	"net"
	"os"
	"strconv"

	pkgconfig "oa.98ent.com/p9/game-connector/pkg/config"
	"oa.98ent.com/p9/game-connector/pkg/deps"
	"oa.98ent.com/p9/game-connector/pkg/infra/discovery"
	"oa.98ent.com/p9/game-connector/rpc/internal/config"
	"oa.98ent.com/p9/game-connector/rpc/internal/server"
	"oa.98ent.com/p9/game-connector/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

var configFile = flag.String("f", "etc/game_connector.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	b, err := c.ConfigCenter.Bootstrap()
	logx.Must(err)
	cfg, err := pkgconfig.Load(b, pkgconfig.EtcdFactory(b))
	logx.Must(err)
	d, err := deps.New(b, cfg)
	logx.Must(err)
	proc.AddShutdownListener(d.Orders.Close)

	ctx := svc.NewServiceContext(c, d)

	s := zrpc.MustNewServer(c.RpcServerConf, func(g *grpc.Server) {
		server.Register(g, ctx)

		// 开发和测试环境额外开启服务反射
		if c.Mode == service.DevMode || c.Mode == service.TestMode {
			reflection.Register(g)
		}
	})
	defer s.Stop()
	s.AddOptions(server.Options(c)...)
	registerInEtcd(b)

	logx.Infof("starting rpc server at %s", c.ListenOn)
	s.Start()
}

// registerInEtcd puts this instance in the platform's service discovery so other services can dial its
// gRPC port. It is opt-in: only when ADVERTISE_HOST and ADVERTISE_PORT are set, so a dev instance never
// joins the rotation by accident. SERVICE_NAME (default game-connector), ETCD_NAMESPACE and
// ETCD_REGISTER_TTL (seconds) are optional.
func registerInEtcd(b pkgconfig.Bootstrap) {
	host, port := os.Getenv("ADVERTISE_HOST"), os.Getenv("ADVERTISE_PORT")
	if host == "" || port == "" {
		logx.Info("etcd service registration is off (set ADVERTISE_HOST and ADVERTISE_PORT to turn it on)")
		return
	}
	name := os.Getenv("SERVICE_NAME")
	if name == "" {
		name = "game-connector"
	}
	ttl, _ := strconv.ParseInt(os.Getenv("ETCD_REGISTER_TTL"), 10, 64)
	reg, err := discovery.Register(b.Etcd(), os.Getenv("ETCD_NAMESPACE"), name, net.JoinHostPort(host, port), ttl)
	logx.Must(err)
	proc.AddShutdownListener(reg.Stop)
}
