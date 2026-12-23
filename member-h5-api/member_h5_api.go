// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package main

import (
	"flag"
	"fmt"

	"oa.98ent.com/p9/member-h5-api/internal/config"
	"oa.98ent.com/p9/member-h5-api/internal/handler"
	"oa.98ent.com/p9/member-h5-api/internal/svc"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	localmw "oa.98ent.com/p9/member-h5-api/internal/middleware"
)

var configFile = flag.String("f", "etc/member_h5_api.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	// go-zero 的 HTTP 请求日志可能记录错误请求的密码。
	c.Middlewares.Log = false
	ctx, err := svc.NewServiceContext(c)
	logx.Must(err)

	server := rest.MustNewServer(c.RestConf)
	defer server.Stop()

	// 注册全局中间件
	// 注册 User-Agent / 设备码 / 语言 中间件，供下游 RPC 读取
	server.Use(localmw.ClientMeta)

	handler.RegisterHandlers(server, ctx)
	fmt.Printf("Starting server at %s:%d...\n", c.Host, c.Port)
	server.Start()
}
