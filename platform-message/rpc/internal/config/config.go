package config

import (
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/platform-message/pkg/database"
	"oa.98ent.com/p9/platform-message/rpc/internal/dispatchws"
	"oa.98ent.com/p9/platform-message/rpc/internal/sender"
)

type Config struct {
	LogCenterRpc *zrpc.RpcClientConf `json:",optional"` // 本站日志中心；未配置时跳过审计，不影响原业务。
	zrpc.RpcServerConf
	DatabaseConf database.DatabaseConf // 消息业务使用的 PostgreSQL 数据库。
	DispatchWS   dispatchws.Config     `json:",optional"` // 可选的调度服务 WS 连接。
	NoticeSender sender.Config         `json:",optional"` // 可选的到期通知发送任务，默认关闭。
}
