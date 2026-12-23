// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package svc

import (
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
	"oa.98ent.com/p9/common/audit"
	logpb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"
	"oa.98ent.com/p9/platform-base/rpc/client/nicknameservice"

	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/common/coreadapt"
	coremiddleware "oa.98ent.com/p9/core/common/middleware"
	"oa.98ent.com/p9/core/rpc/coreclient"
	"oa.98ent.com/p9/platform-base/api/internal/config"
	"oa.98ent.com/p9/platform-base/api/internal/locales"
	"oa.98ent.com/p9/platform-base/pkg/api/rpcerror"
	"oa.98ent.com/p9/platform-base/rpc/client/currencyservice"
	"oa.98ent.com/p9/platform-base/rpc/client/defaultavatarframeservice"
	"oa.98ent.com/p9/platform-base/rpc/client/defaultavatarservice"
	"oa.98ent.com/p9/platform-base/rpc/client/pingservice"
	"oa.98ent.com/p9/platform-base/rpc/client/regionservice"
	"oa.98ent.com/p9/platform-base/rpc/client/timezoneservice"
	"oa.98ent.com/p9/platform-base/rpc/client/vipdefaulticonservice"
)

// ServiceContext 服务上下文
type ServiceContext struct {
	LogCenterRpc audit.Reporter // 统一操作审计；未配置时沿用原业务处理。
	// 服务配置
	Nicknames nicknameservice.NicknameService
	Config    config.Config // 服务配置

	// Core
	Core coreclient.Core // Core RPC客户端

	// Platform Base RPC
	DefaultAvatarRpc      defaultavatarservice.DefaultAvatarService           // 默认头像 RPC
	DefaultAvatarFrameRpc defaultavatarframeservice.DefaultAvatarFrameService // 默认头像框 RPC
	PingRpc               pingservice.PingService                             // Ping RPC
	TimezoneRpc           timezoneservice.TimezoneService                     // 时区RPC
	CurrencyRpc           currencyservice.CurrencyService                     // 货币RPC
	RegionRpc             regionservice.RegionService                         // 国家地区RPC
	VipDefaultIconRpc     vipdefaulticonservice.VipDefaultIconService         // 默认VIP图标RPC

	// 多语言
	Trans    *i18n.Translator // API翻译器
	I18nLang rest.Middleware  // Core多语言中间件

	// 认证权限
	Jwt       rest.Middleware // JWT认证中间件
	Authority rest.Middleware // 权限校验中间件

	// 日志
	ActionLog rest.Middleware // 操作日志中间件
	ErrorLog  rest.Middleware // 错误日志中间件
}

// NewServiceContext 创建服务上下文
func NewServiceContext(c config.Config) *ServiceContext {
	// 创建API翻译器
	trans, err := i18n.New(c.I18n, locales.FS)
	logx.Must(err)

	// ============================== Platform Base RPC ==============================

	// 创建Platform Base RPC客户端，并注册RPC错误拦截器
	platformBaseClient := zrpc.MustNewClient(
		c.PlatformBaseRpc,
		zrpc.WithUnaryClientInterceptor(rpcerror.UnaryClientInterceptor),
	)

	// ============================== Core RPC ==============================

	// 创建Core RPC客户端
	coreClient := zrpc.MustNewClient(c.CoreRpc)
	coreCli := coreclient.NewCore(coreClient)

	// 设置Core多语言词典加载器
	coreadapt.SetDictLoader(coreCli)

	// 创建Core认证适配器
	auth := coreadapt.Auth(coreCli)

	// ============================== Service Context ==============================

	return &ServiceContext{
		LogCenterRpc: newAuditReporter(c.LogCenterRpc), // 当前服务的操作日志上报客户端。
		// 服务配置
		Config:    c,
		Nicknames: nicknameservice.NewNicknameService(platformBaseClient), // 服务配置

		// Core
		Core: coreCli, // Core RPC客户端

		// Platform Base RPC
		DefaultAvatarRpc:      defaultavatarservice.NewDefaultAvatarService(platformBaseClient),           // 默认头像 RPC
		DefaultAvatarFrameRpc: defaultavatarframeservice.NewDefaultAvatarFrameService(platformBaseClient), // 默认头像框 RPC
		PingRpc:               pingservice.NewPingService(platformBaseClient),                             // Ping RPC
		TimezoneRpc:           timezoneservice.NewTimezoneService(platformBaseClient),                     // 时区RPC
		CurrencyRpc:           currencyservice.NewCurrencyService(platformBaseClient),                     // 货币RPC
		RegionRpc:             regionservice.NewRegionService(platformBaseClient),                         // 国家地区RPC
		VipDefaultIconRpc:     vipdefaulticonservice.NewVipDefaultIconService(platformBaseClient),         // 默认VIP图标RPC

		// 多语言
		Trans:    trans,                                                     // API翻译器
		I18nLang: i18n.NewI18nLangMiddleware(c.I18n.DefaultLanguage).Handle, // Core多语言中间件

		// 认证权限
		Jwt:       coremiddleware.JWT(auth),       // JWT认证中间件
		Authority: coremiddleware.Authority(auth), // 权限校验中间件

		// 日志
		ActionLog: coremiddleware.ActionLog(coreadapt.ActionRecorder(coreCli)),       // 操作日志中间件
		ErrorLog:  coremiddleware.ErrorLog(c.Name, coreadapt.ErrorRecorder(coreCli)), // 错误日志中间件
	}
}

// newAuditReporter 复用团队日志SDK；不等待日志服务上线，缺配置或配置错误只停用审计。
func newAuditReporter(conf *zrpc.RpcClientConf) audit.Reporter {
	if conf == nil {
		return nil
	}
	clientConf := *conf        // 仅修改日志连接副本，不改变其他RPC的连接方式。
	clientConf.NonBlock = true // 日志服务离线不阻塞本服务启动；失败上报由audit.Change记录。
	zrpc.DontLogClientContentForMethod(logpb.LogCenter_ReportEvent_FullMethodName)
	transport, err := zrpc.NewClient(clientConf)
	if err != nil {
		logx.Errorw("日志客户端配置无效，审计未启用；服务继续运行", logx.Field("error", err))
		return nil
	}
	reporter, err := sdk.New(logpb.NewLogCenterClient(transport.Conn()), "platform-base", nil)
	if err != nil {
		_ = transport.Conn().Close()
		logx.Errorw("日志SDK初始化失败，审计未启用；服务继续运行", logx.Field("error", err))
		return nil
	}
	return reporter // 操作人和站点由SDK从当前可信请求上下文读取，不额外查询数据库。
}
