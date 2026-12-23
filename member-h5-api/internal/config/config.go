package config

import (
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
)

// RegistrationConf 定义会员注册队列和注册归属配置。
type RegistrationConf struct {
	Workers      int `json:",default=4,range=[1:]"` // 最大并行注册协程数
	BalanceCount int `json:",default=4,range=[1:]"` // 等待任务超过此数量时允许并行处理
}

// Config 定义 H5 API 服务的运行配置。
type Config struct {
	rest.RestConf
	OperatorBaseRpc   zrpc.RpcClientConf
	CrmRpc            zrpc.RpcClientConf
	OperatorWalletRpc zrpc.RpcClientConf
	OperatorGameRpc   zrpc.RpcClientConf
	IntegrationRpc    zrpc.RpcClientConf
	// CoreRpc           zrpc.RpcClientConf
}
