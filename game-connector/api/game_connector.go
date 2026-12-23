// Command game_connector_api is the game vendor gateway's REST service: player launch, vendor wallet
// callbacks, back office, and the settlement sweepers those callbacks feed. The gRPC side (hq-bo catalog pulls,
// game-user-service launches) is the rpc binary (../rpc).
//
// Config: the yaml (-f) holds the listener and where etcd is; everything else is in etcd (pkg/config) or, for
// vendor credentials, the database (pkg/core/vendorcfg).
package main

import (
	"flag"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/config"
	"oa.98ent.com/p9/game-connector/api/internal/handler"
	cq9handler "oa.98ent.com/p9/game-connector/api/internal/handler/cq9"
	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	pkgconfig "oa.98ent.com/p9/game-connector/pkg/config"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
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

	sc, err := svc.NewServiceContext(b, cfg)
	logx.Must(err)

	// After the HTTP server stops no callback can queue audit rows any more; flush what is queued.
	proc.AddShutdownListener(sc.Orders.Close)

	// a wrong uri or method under /cq9 gets CQ9's own error body
	server := rest.MustNewServer(c.RestConf, rest.WithNotFoundHandler(cq9handler.Fallback(http.StatusNotFound)), rest.WithNotAllowedHandler(cq9handler.Fallback(http.StatusMethodNotAllowed)))
	httpx.SetErrorHandlerCtx(middleware.ErrorHandler)
	server.Use(middleware.ClientIP)
	handler.RegisterHandlers(server, sc)

	group := service.NewServiceGroup()
	defer group.Stop()
	group.Add(server)
	for _, sw := range sc.Sweepers() {
		group.Add(sw)
	}
	logx.Infof("%s listening on %s:%d (%s)", c.Name, c.Host, c.Port, c.Mode)
	group.Start()
}
