package svc

import (
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/api/internal/config"
	corei18n "oa.98ent.com/p9/core/api/internal/i18n"
	"oa.98ent.com/p9/core/common/coreadapt"
	"oa.98ent.com/p9/core/common/middleware"
	"oa.98ent.com/p9/core/rpc/coreclient"
	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
)

type ServiceContext struct {
	AuditQuery      *sdk.QueryClient
	Config          config.Config
	Core            coreclient.Core  // Core RPC客户端
	Authority       rest.Middleware  // 权限中间件
	Jwt             rest.Middleware  // JWT中间件
	JwtWithoutError rest.Middleware  // JWTWithoutError中间件，不返回错误
	ActionLog       rest.Middleware  // 操作日志中间件
	ErrorLog        rest.Middleware  // 错误日志中间件
	Trans           *i18n.Translator // 多语言翻译器
}

func NewServiceContext(c config.Config) *ServiceContext {
	cli := zrpc.MustNewClient(c.CoreRpc)
	coreCli := coreclient.NewCore(cli)
	// 权限中间件适配器
	auth := coreadapt.Auth(coreCli)
	// 设置多语言字典加载器
	coreadapt.SetDictLoader(coreCli)
	// 创建多语言翻译器
	trans, err := i18n.New(c.I18n, corei18n.LocaleFS)
	logx.Must(err)

	return &ServiceContext{
		AuditQuery:      newAuditQuery(c),
		Trans:           trans,
		Config:          c,
		Core:            coreCli,
		Jwt:             middleware.JWT(auth),
		JwtWithoutError: middleware.JWTWithoutError(auth),
		Authority:       middleware.Authority(auth),
		ActionLog:       middleware.ActionLog(coreadapt.ActionRecorder(coreCli)),
		ErrorLog:        middleware.ErrorLog(c.Name, coreadapt.ErrorRecorder(coreCli)),
	}
}

func newAuditQuery(c config.Config) *sdk.QueryClient {
	if c.LogCenterRpc == nil {
		return nil
	}
	zrpc.DontLogClientContentForMethod(pb.LogCenter_ListEvents_FullMethodName)
	zrpc.DontLogClientContentForMethod(pb.LogCenter_GetEvent_FullMethodName)
	return sdk.NewQueryClient(pb.NewLogCenterClient(zrpc.MustNewClient(*c.LogCenterRpc).Conn()))
}
