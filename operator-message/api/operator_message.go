// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package main

import (
	"flag"
	"fmt"

	"oa.98ent.com/p9/operator-message/api/internal/config"
	"oa.98ent.com/p9/operator-message/api/internal/handler"
	"oa.98ent.com/p9/operator-message/api/internal/svc"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/rest"
)

var configFile = flag.String("f", "etc/operator_message.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	server := rest.MustNewServer(c.RestConf)
	defer server.Stop()

	ctx := svc.NewServiceContext(c)
	stopEvents := ctx.StartEvents()    // Redis订阅、Core登记及会员Broker管理在后台执行，不等待依赖才监听。
	proc.AddWrapUpListener(stopEvents) // 收到退出信号即取消后台登记及WS；重复清理只执行一次。
	defer stopEvents()
	handler.RegisterHandlers(server, ctx)

	fmt.Printf("Starting server at %s:%d...\n", c.Host, c.Port)
	server.Start()
}
