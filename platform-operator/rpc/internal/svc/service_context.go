package svc

import (
	"oa.98ent.com/p9/common/audit"
	logpb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"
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
		LogCenterRpc:    newAuditReporter(c.LogCenterRpc), // 当前服务的操作日志上报客户端。
		MaintenanceWake: make(chan struct{}, 1),           // 不增加连接或启动等待。
		Config:          c,
		DB:              db,

		// Node Dispatch RPC
		NodeDispatchDispatchRpc:     nodedispatchdispatchservice.NewDispatchService(nodeDispatchClient),         // 调度任务RPC
		NodeDispatchOperatorNodeRpc: nodedispatchoperatornodeservice.NewOperatorNodeService(nodeDispatchClient), // 分站部署节点RPC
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
	reporter, err := sdk.New(logpb.NewLogCenterClient(transport.Conn()), "platform-operator", nil)
	if err != nil {
		_ = transport.Conn().Close()
		logx.Errorw("日志SDK初始化失败，审计未启用；服务继续运行", logx.Field("error", err))
		return nil
	}
	return reporter // 操作人和站点由SDK从当前可信请求上下文读取，不额外查询数据库。
}
