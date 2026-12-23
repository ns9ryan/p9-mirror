package config

import "github.com/zeromicro/go-zero/zrpc"

// Config 节点代理配置
type Config struct {
	NodeCode    string          // 节点业务编码
	AuthSecret  string          // 节点认证密钥
	Dispatch    DispatchConf    // 调度中心连接配置
	Nginx       NginxConf       // Nginx 配置
	NoticeWS    NoticeWSConf    `json:",optional"` // 独立通知连接，默认关闭，复用当前节点身份。
	Maintenance MaintenanceConf `json:",optional"` // 本站后台维护执行与提醒，失败不阻止原节点启动。

	PlatformOperatorRpc zrpc.RpcClientConf // 总网分站RPC配置
	OperatorBaseRpc     zrpc.RpcClientConf // 当前节点分站基础RPC配置
	PlatformCoreRpc     zrpc.RpcClientConf // 总网Core RPC配置
	OperatorCoreRpc     zrpc.RpcClientConf // 分站Core RPC配置
	OperatorGameRpc     zrpc.RpcClientConf // 当前节点游戏RPC配置

	OperatorCrmRpc     *zrpc.RpcClientConf `json:",optional"` // 当前节点CRM初始化RPC，可选，仅使用Endpoints直连。
	OperatorMessageRpc *zrpc.RpcClientConf `json:",optional"` // 可选分站消息RPC，仅Endpoints直连且非阻塞。
}

// MaintenanceConf 只处理后台管理员，关闭执行后台不清除base已保存计划。
type MaintenanceConf struct {
	Enabled bool   `json:",optional"` // 默认false；收到指令或到点检查Core，转发独立运行，空闲30秒补漏。
	Secret  string `json:",optional"` // agent调用本站base及Core会话RPC的独立明文密钥，对应Core的MaintenanceSecretHash。
}

// NoticeWSConf 配置通知后台；关闭或通知连接失败时保留原节点连接流程。
type NoticeWSConf struct {
	Enabled       bool   `json:",optional"` // true开启，默认false。
	URL           string `json:",optional"` // 调度ws/wss地址，路径为/ws/notice。
	RpcSecret     string `json:",optional"` // 保存通知的服务密钥，所有分站共用，不写日志。
	MaxAttempts   int    `json:",optional"` // 当前节点连续连接失败的最大尝试次数，非正值使用5。
	RetryInterval int64  `json:",optional"` // 重连间隔毫秒数，非正值使用5000。
}

// DispatchConf 调度中心连接配置
type DispatchConf struct {
	WebSocketURL string // WebSocket连接地址
}

// NginxConf Nginx 配置
type NginxConf struct {
	ConfDirPath   string // Nginx 配置目录路径（例如：/home/bbs/docker-compose/deploy/nginx/conf.d）
	ContainerName string // Nginx 容器名称（默认：p9-nginx）
	PortMap       NginxPortMap
}

// NginxPortMap Nginx 端口映射
type NginxPortMap struct {
	Core     int // Core API 端口
	Base     int // Base API 端口
	Game     int // Game API 端口
	Operator int // Operator API 端口
	Dispatch int // Dispatch API 端口
}
