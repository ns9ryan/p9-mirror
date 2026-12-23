// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

package main

import (
	_ "embed"
	"flag"
	"fmt"
	"net/http"

	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/common/response"
	"oa.98ent.com/p9/common/validate"
	"oa.98ent.com/p9/core/api/internal/catalog"
	"oa.98ent.com/p9/core/api/internal/config"
	"oa.98ent.com/p9/core/api/internal/handler"
	"oa.98ent.com/p9/core/api/internal/svc"
	"oa.98ent.com/p9/core/common/middleware"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
)

var configFile = flag.String("f", "etc/core.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	// 创建参数校验器
	v, err := validate.New(c.I18n.DefaultLanguage)
	logx.Must(err)
	// 注册全局参数校验器
	httpx.SetValidator(v)

	server := rest.MustNewServer(c.RestConf, rest.WithCors(c.CROSConf.Address))
	defer server.Stop()
	// 注册I18n语言中间件
	server.Use(i18n.NewI18nLangMiddleware(c.I18n.DefaultLanguage).Handle)
	// 注册客户端 IP 中间件
	server.Use(middleware.ClientIP)
	// 注册服务上下文
	ctx := svc.NewServiceContext(c)
	// 注册错误日志中间件
	server.Use(ctx.ErrorLog)

	// 注册HTTPX的OK和Error处理函数
	response.SetupHTTPX(ctx.Trans, c.GetI18nCode(), c.IsDebug())

	// 注册菜单、API目录、多语言数据
	logx.Must(catalog.Register(ctx))
	// 注册API路由
	handler.RegisterHandlers(server, ctx)
	handler.RegisterAuditRoutes(server, ctx)
	// 调试模式下注册swagger接口文档路由
	if c.IsDebug() {
		registerSwagger(server)
	}

	fmt.Printf("Starting server at %s:%d...\n", c.Host, c.Port)
	server.Start()
}

//go:embed swagger/core.json
var swaggerSpec []byte

const swaggerUIHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8">
  <title>Core API</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.ui = SwaggerUIBundle({
      url: "/swagger.json",
      dom_id: "#swagger-ui",
      presets: [SwaggerUIBundle.presets.apis],
      layout: "BaseLayout"
    });
  </script>
</body>
</html>
`

// registerSwagger 注册swagger接口文档路由
func registerSwagger(server *rest.Server) {
	server.AddRoutes([]rest.Route{
		{
			Method: http.MethodGet,
			Path:   "/swagger.json",
			Handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				_, _ = w.Write(swaggerSpec)
			},
		},
		{
			Method: http.MethodGet,
			Path:   "/swagger",
			Handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(swaggerUIHTML))
			},
		},
	})
}
