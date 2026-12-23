package svc

import (
	"context"
	"fmt"
	"strings"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/entdb"
	"oa.98ent.com/p9/core/rpc/casbinx"
	"oa.98ent.com/p9/core/rpc/ent"
	"oa.98ent.com/p9/core/rpc/ent/migrate"
	_ "oa.98ent.com/p9/core/rpc/ent/runtime"
	"oa.98ent.com/p9/core/rpc/internal/config"
	"oa.98ent.com/p9/core/rpc/service"
	logpb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
)

const (
	platformAuditSource = "platform-core-rpc"
	operatorAuditSource = "operator-core-rpc"
)

type ServiceContext struct {
	Config       config.Config
	Deps         *service.Deps
	LogCenterRpc audit.Reporter
}

func NewServiceContext(c config.Config) *ServiceContext {
	zrpc.DontLogContentForMethod("/core.Core/sessionVersions")
	zrpc.DontLogContentForMethod("/core.Core/revokeUserSession")
	mode := strings.ToLower(strings.TrimSpace(c.PartnerMode))
	if mode != service.ModeOff && mode != service.ModeOn {
		logx.Must(fmt.Errorf("PartnerMode must be off or on"))
	}
	ctx := context.Background()
	drv, err := entdb.Open(c.DB.Driver, c.DB.DSN)
	logx.Must(err)

	// 创建Ent客户端配置
	entOpts := []ent.Option{
		// ent.Log(logx.Info), // 使用go-zero日志输出SQL
		ent.Driver(drv), // 设置数据库驱动
	}

	// 开发和测试环境开启Ent调试模式
	if c.IsDebug() {
		entOpts = append(entOpts, ent.Debug())
	}
	// 创建Ent客户端
	client := ent.NewClient(entOpts...)
	// 创建数据库表
	logx.Must(client.Schema.Create(ctx, migrate.WithDropIndex(true), migrate.WithDropColumn(true)))
	// 初始化Redis客户端
	var rds redis.UniversalClient
	if c.DataRedis.Host != "" {
		rds = redis.NewClient(&redis.Options{
			Addr:     c.DataRedis.Host,
			Password: c.DataRedis.Pass,
			DB:       c.DataRedis.DB,
		})
	}
	// 初始化Casbin
	enforcer, err := casbinx.New(client, rds)
	logx.Must(err)

	prefix := c.APIPrefix
	if prefix == "" {
		prefix = "/core"
	}
	// 初始化deps，封装数据库操作依赖
	deps := &service.Deps{
		Client:                client,
		MaintenanceDB:         drv, // 同库原连接，Core不再管理维护表。
		Enforcer:              enforcer,
		Redis:                 rds,
		Mode:                  mode,
		JWTSecret:             c.Jwt.AccessSecret,
		JWTExpire:             c.Jwt.AccessExpire,
		JWTRefreshSecret:      c.Jwt.RefreshSecret,
		JWTRefreshExpire:      c.Jwt.RefreshExpire,
		APIPrefix:             prefix,
		InitToken:             c.InitToken,
		MaintenanceSecretHash: c.MaintenanceSecretHash, // 不新增连接或启动必需配置，缺失时维护写请求拒绝。
	}
	var reporter audit.Reporter
	if len(c.LogCenterRpc.Endpoints) > 0 || c.LogCenterRpc.Target != "" || c.LogCenterRpc.Etcd.Key != "" {
		audit.SetFailureDictLoader(deps.GetI18nDict)
		source := platformAuditSource
		if mode == service.ModeOn {
			source = operatorAuditSource
		}
		zrpc.DontLogClientContentForMethod(logpb.LogCenter_ReportEvent_FullMethodName)
		client := zrpc.MustNewClient(c.LogCenterRpc)
		auditClient, err := sdk.New(logpb.NewLogCenterClient(client.Conn()), source, nil)
		logx.Must(err)
		reporter = auditClient
	}
	return &ServiceContext{
		Config:       c,
		Deps:         deps,
		LogCenterRpc: reporter,
	}
}
