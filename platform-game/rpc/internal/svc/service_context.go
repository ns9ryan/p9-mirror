package svc

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/game-connector/rpc/client/vendorgameservice"
	logpb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"
	nodedispatchdispatchservice "oa.98ent.com/p9/node-dispatch/rpc/client/dispatchservice"
	nodedispatchoperatornodeservice "oa.98ent.com/p9/node-dispatch/rpc/client/operatornodeservice"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/ent/migrate"
	_ "oa.98ent.com/p9/platform-game/rpc/ent/runtime"
	"oa.98ent.com/p9/platform-game/rpc/internal/config"
	"oa.98ent.com/p9/platform-game/rpc/internal/dao"
)

type ServiceContext struct {
	Config     config.Config
	DB         *ent.Client  // Ent数据库客户端
	DAOManager *dao.Manager // DAO管理器

	// Log Center RPC
	LogCenterRpc audit.Reporter // 审计日志上报器

	// Node Dispatch RPC
	NodeDispatchDispatchRpc     nodedispatchdispatchservice.DispatchService         // 调度任务RPC
	NodeDispatchOperatorNodeRpc nodedispatchoperatornodeservice.OperatorNodeService // 分站部署节点RPC

	// Game Vendor Gateway RPC
	GameVendorGatewayRpc vendorgameservice.VendorGameService // 游戏厂商网关客户端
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

	// ============================== Game Vendor Gateway RPC ==============================

	// 创建Game Vendor Gateway RPC客户端
	gameVendorGatewayClient := zrpc.MustNewClient(c.GameVendorGatewayRpc)

	// 创建Log Center RPC客户端
	zrpc.DontLogClientContentForMethod(logpb.LogCenter_ReportEvent_FullMethodName)
	transport := zrpc.MustNewClient(c.LogCenterRpc)
	logCenterRpc, err := sdk.New(logpb.NewLogCenterClient(transport.Conn()), "platform-game-rpc", nil)
	if err != nil {
		logx.Errorf("failed to create log center RPC client: %v", err)
	}

	return &ServiceContext{
		Config:       c,
		DB:           db,
		DAOManager:   dao.NewManager(db),
		LogCenterRpc: logCenterRpc, // 审计日志上报器

		// Node Dispatch RPC
		NodeDispatchDispatchRpc:     nodedispatchdispatchservice.NewDispatchService(nodeDispatchClient),         // 调度任务RPC
		NodeDispatchOperatorNodeRpc: nodedispatchoperatornodeservice.NewOperatorNodeService(nodeDispatchClient), // 分站部署节点RPC

		// Game Vendor Gateway RPC
		GameVendorGatewayRpc: vendorgameservice.NewVendorGameService(gameVendorGatewayClient), // 游戏厂商网关客户端
	}
}

func (s *ServiceContext) MustMigrate() {
	ctx := context.Background()

	// 根据 Ent Schema 自动创建或更新数据库结构
	logx.Must(
		s.DB.Schema.Create(
			ctx,
			migrate.WithForeignKeys(false), // 不创建数据库外键
			migrate.WithDropColumn(true),   // 允许删除废弃列
			migrate.WithDropIndex(true),    // 允许删除废弃索引
		),
	)

}
