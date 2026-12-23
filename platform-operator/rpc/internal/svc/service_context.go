package svc

import (
	"oa.98ent.com/p9/common/audit"
	nodedispatchdispatchservice "oa.98ent.com/p9/node-dispatch/rpc/client/dispatchservice"
	nodedispatchoperatornodeservice "oa.98ent.com/p9/node-dispatch/rpc/client/operatornodeservice"
	"oa.98ent.com/p9/platform-operator/rpc/ent"
	_ "oa.98ent.com/p9/platform-operator/rpc/ent/runtime"
	"oa.98ent.com/p9/platform-operator/rpc/internal/config"
	"oa.98ent.com/p9/platform-operator/rpc/internal/dispatchws"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
)

type ServiceContext struct {
	LogCenterRpc    audit.Reporter // 统一操作审计；未配置时沿用原业务处理。
	MaintenanceWake chan struct{}  // 提交后合并唤醒，任务仍以数据库为准。
	Config          config.Config
	DB              *ent.Client // Ent数据库客户端

	// Node Dispatch RPC
	NodeDispatchDispatchRpc     nodedispatchdispatchservice.DispatchService         // 调度任务RPC
	NodeDispatchOperatorNodeRpc nodedispatchoperatornodeservice.OperatorNodeService // 分站部署节点RPC
	DispatchWS                  *dispatchws.Client                                  // 可选 WS 客户端，nil 表示未启用。
}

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

	// ============================== Node Dispatch RPC ==============================

	// 创建Node Dispatch RPC客户端
	nodeDispatchClient := zrpc.MustNewClient(c.NodeDispatchRpc)

	// ============================== Service Context ==============================

	return &ServiceContext{
		MaintenanceWake: make(chan struct{}, 1), // 不增加连接或启动等待。
		Config:          c,
		DB:              db,

		// Node Dispatch RPC
		NodeDispatchDispatchRpc:     nodedispatchdispatchservice.NewDispatchService(nodeDispatchClient),         // 调度任务RPC
		NodeDispatchOperatorNodeRpc: nodedispatchoperatornodeservice.NewOperatorNodeService(nodeDispatchClient), // 分站部署节点RPC
	}
}
