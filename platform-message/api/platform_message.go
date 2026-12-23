// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package main

import (
	"flag"
	"fmt"

	"oa.98ent.com/p9/platform-message/api/internal/config"
	"oa.98ent.com/p9/platform-message/api/internal/handler"
	"oa.98ent.com/p9/platform-message/api/internal/svc"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/rest"
)

var configFile = flag.String("f", "etc/platform_message.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	server := rest.MustNewServer(c.RestConf)
	defer server.Stop()

	ctx := svc.NewServiceContext(c)
	stopCatalog := ctx.StartCatalog()   // 后台登记权限目录，不等待登记结果才监听。
	proc.AddWrapUpListener(stopCatalog) // 退出信号取消在途登记和重试等待。
	defer stopCatalog()
	handler.RegisterHandlers(server, ctx)

	fmt.Printf("Starting server at %s:%d...\n", c.Host, c.Port)
	server.Start()
}
