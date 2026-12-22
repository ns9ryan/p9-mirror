package config

import (
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/operator-activity/pkg/database"
)

type Config struct {
	zrpc.RpcServerConf
	// 数据库配置
	DatabaseConf database.DatabaseConf
	KafkaConfig  KafkaConfig
	RedisConf    RedisConf
	// 游戏服务 RPC 配置
	OperatorBaseRpc   zrpc.RpcClientConf
	OperatorWalletRpc zrpc.RpcClientConf
	// CRM RPC 配置
	CrmRpc zrpc.RpcClientConf
}

func (c Config) IsDebug() bool {
	return c.Mode == service.DevMode || c.Mode == service.TestMode
}

type RedisConf struct {
	Address  string
	Password string
	DB       int
}

type KafkaConfig struct {
	ACLPrefix string   // Kafka ACL前缀
	Brokers   []string // Kafka brokers列表
	Username  string   // Kafka username
	Password  string   // Kafka password
	CaFile    string   // Kafka CA证书文件路径
}
