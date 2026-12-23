package svc

import (
	"context"

	coreservice "oa.98ent.com/p9/core/rpc/coreclient"
	"oa.98ent.com/p9/node-agent/internal/config"
	"oa.98ent.com/p9/node-agent/internal/domain"
	"oa.98ent.com/p9/node-agent/internal/task"
	"oa.98ent.com/p9/node-agent/internal/websocket"
	operatorbaseservice "oa.98ent.com/p9/operator-base/rpc/client/operatorservice"
	crminitservice "oa.98ent.com/p9/operator-crm/service/crm/rpc/client/init"
	operatorgameservice "oa.98ent.com/p9/operator-game/rpc/client/publishdataservice"
	"oa.98ent.com/p9/operator-message/rpc/client/noticeservice"
	platformoperatorservice "oa.98ent.com/p9/platform-operator/rpc/client/operatorservice"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
)

// ServiceContext 服务上下文
type ServiceContext struct {
	Config             config.Config                       // 服务配置
	Task               *task.Service                       // 调度任务执行服务
	WebSocket          *websocket.Client                   // 节点WebSocket客户端
	NoticeRpc          noticeservice.NoticeService         // 可选分站通知保存RPC，不影响原节点任务。
	MaintenanceBaseRpc operatorbaseservice.OperatorService // 复用本站base连接管理维护任务。
	MaintenanceRpc     coreservice.Core                    // 复用现有本站Core连接，处理后台维护。
}

// NewServiceContext 创建服务上下文
func NewServiceContext(c config.Config) *ServiceContext {
	for _, method := range []string{"/core.Core/sessionVersions", "/core.Core/revokeUserSession",
		"/operator_base.OperatorService/PrepareMaintenanceRotation", "/operator_base.OperatorService/PollMaintenance"} {
		zrpc.DontLogClientContentForMethod(method) // 服务会话摘要不输出到RPC日志。
	}
	// 创建总网分站RPC客户端
	platformOperatorClient := zrpc.MustNewClient(c.PlatformOperatorRpc)
	platformOperatorRpc := platformoperatorservice.NewOperatorService(platformOperatorClient)

	// 创建当前节点分站基础RPC客户端
	operatorBaseClient := zrpc.MustNewClient(c.OperatorBaseRpc)
	operatorBaseRpc := operatorbaseservice.NewOperatorService(operatorBaseClient)

	// 创建总网Core RPC客户端
	platformCoreClient := zrpc.MustNewClient(c.PlatformCoreRpc)
	platformCoreRpc := coreservice.NewCore(platformCoreClient)

	// 创建分站Core RPC客户端
	operatorCoreClient := zrpc.MustNewClient(c.OperatorCoreRpc)
	operatorCoreRpc := coreservice.NewCore(operatorCoreClient)

	// 创建当前节点游戏RPC客户端
	operatorGameClient := zrpc.MustNewClient(c.OperatorGameRpc)
	operatorGameRpc := operatorgameservice.NewPublishDataService(operatorGameClient)

	// 创建调度任务执行服务
	taskService := task.NewService(platformOperatorRpc, operatorBaseRpc, platformCoreRpc, operatorCoreRpc, operatorGameRpc)
	// 仅创建可选CRM客户端；实际初始化在发布分站任务中执行，不在节点启动时写库。
	taskService.MaintenanceSecret = c.Maintenance.Secret // 不新增RPC连接或启动等待。
	taskService.CrmInitRpc = newCrmInitClient(c.OperatorCrmRpc)

	// 初始化 Nginx 管理器
	ctx := context.Background()
	domainManager := domain.NewManager(ctx, c)
	taskService.DomainManager = domainManager

	// 创建节点WebSocket客户端
	webSocketClient := websocket.NewClient(c, taskService)
	// 分站消息RPC与原运维依赖分开，缺配置或创建失败不停止原启动。
	noticeRpc := newNoticeClient(c.OperatorMessageRpc)

	return &ServiceContext{
		Config:             c,               // 服务配置
		Task:               taskService,     // 调度任务执行服务
		WebSocket:          webSocketClient, // 节点WebSocket客户端
		NoticeRpc:          noticeRpc,       // 只供通知处理入口调用。
		MaintenanceRpc:     operatorCoreRpc,
		MaintenanceBaseRpc: operatorBaseRpc, // 不新增连接或启动等待。
	}
}

// newNoticeClient 仅创建非阻塞直连客户端，不等待分站消息服务上线；请求时才处理下游错误。
func newNoticeClient(conf *zrpc.RpcClientConf) noticeservice.NoticeService {
	if conf == nil {
		return nil
	}
	if len(conf.Endpoints) == 0 {
		logx.Error("分站消息RPC未配置Endpoints，通知保存不可用，原节点继续运行")
		return nil
	}
	clientConf := *conf // 复制本人通知客户端配置，避免改写其他原有RPC客户端设置。
	clientConf.NonBlock = true
	clientConf.Target = ""
	clientConf.Etcd.Hosts = nil
	if clientConf.Timeout <= 0 || clientConf.Timeout > 5000 {
		clientConf.Timeout = 5000
	}
	client, err := zrpc.NewClient(clientConf) // 仅创建非阻塞通知RPC连接，实际保存请求由收到通知后触发。
	if err != nil {
		logx.Error("创建分站消息RPC客户端失败，通知保存不可用，原节点继续运行")
		return nil
	}
	return noticeservice.NewNoticeService(client)
}

// newCrmInitClient 参考CRM可选客户端的写法，缺配置或创建失败不增加节点启动必需依赖。
func newCrmInitClient(conf *zrpc.RpcClientConf) crminitservice.Init {
	if conf == nil || len(conf.Endpoints) == 0 {
		logx.Error("当前节点CRM初始化RPC缺少Endpoints直连配置，发布分站时CRM初始化不可用")
		return nil
	}
	// 强制非阻塞直连，不等待CRM上线，也不使用可能同步等待的etcd发现。
	clientConf := *conf
	clientConf.NonBlock = true
	client, err := zrpc.NewClient(clientConf)
	if err != nil {
		logx.Errorw("创建当前节点CRM初始化RPC客户端失败", logx.Field("error", err))
		return nil
	}
	return crminitservice.NewInit(client)
}
