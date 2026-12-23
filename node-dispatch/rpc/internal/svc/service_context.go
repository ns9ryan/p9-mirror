package svc

import (
	"oa.98ent.com/p9/node-dispatch/rpc/ent"
	_ "oa.98ent.com/p9/node-dispatch/rpc/ent/runtime"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/callback"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/config"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/connection"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/noticeconnection"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/task"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
)

// ServiceContext 服务上下文
type ServiceContext struct {
	Config            config.Config
	DB                *ent.Client               // Ent数据库客户端
	Connections       *connection.Manager       // 节点连接管理器
	Task              *task.Service             // 调度任务服务
	Callback          *callback.Client          // HTTP回调客户端
	NoticeConnections *noticeconnection.Manager // 分站通知连接，与 Agent 连接表分开。
}

// NewServiceContext 创建服务上下文
func NewServiceContext(c config.Config) *ServiceContext {
	// 创建数据库驱动
	driver, err := c.DatabaseConf.NewDriver()
	logx.Must(err)

	// 创建Ent客户端配置
	entOpts := []ent.Option{
		ent.Log(logx.Info), // 使用go-zero日志输出SQL
		ent.Driver(driver), // 设置数据库驱动
	}

	// 开发和测试环境开启Ent调试模式
	if c.Mode == service.DevMode || c.Mode == service.TestMode {
		entOpts = append(entOpts, ent.Debug())
	}

	// 创建Ent数据库客户端
	db := ent.NewClient(entOpts...)

	// 创建节点连接管理器
	connections := connection.NewManager()
	// 通知实例单独登记，不读写原节点记录。
	noticeConnections := noticeconnection.NewManager()

	// 创建调度任务服务
	taskService := task.NewService(db, connections)

	// 创建HTTP回调客户端
	callbackClient, err := callback.NewClient(c.Callback)
	logx.Must(err)

	// 返回服务上下文
	return &ServiceContext{
		Config:            c,
		DB:                db,
		Connections:       connections,
		Task:              taskService,
		Callback:          callbackClient,
		NoticeConnections: noticeConnections, // 独立的分站通知连接表。
	}
}
