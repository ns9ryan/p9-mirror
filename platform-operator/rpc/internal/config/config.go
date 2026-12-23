package config

import (
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/platform-operator/pkg/database"
	"oa.98ent.com/p9/platform-operator/rpc/internal/dispatchws"
)

type Config struct {
	LogCenterRpc        *zrpc.RpcClientConf `json:",optional"` // 本站日志中心；未配置时跳过审计，不影响原业务。
	MaintenanceDispatch struct {
		Enabled bool `json:",optional"` // 开启维护下发，复用DispatchWS；默认关闭。
	} `json:",optional"`

	zrpc.RpcServerConf

	// Node Dispatch RPC配置
	NodeDispatchRpc zrpc.RpcClientConf
	DispatchWS      dispatchws.Config `json:",optional"` // 可选的独立 WS 连接，默认关闭。

	// 数据库配置
	DatabaseConf database.DatabaseConf
}
