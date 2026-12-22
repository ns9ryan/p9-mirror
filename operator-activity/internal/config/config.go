package config

import (
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/operator-activity/pkg/database"
	taskconfig "oa.98ent.com/p9/operator-activity/task/config"
)

type Config struct {
	zrpc.RpcServerConf
	LogCenterRpc *zrpc.RpcClientConf `json:",optional"`
	// 数据库配置
	DatabaseConf database.DatabaseConf
	// 后台CRM RPC配置
	CrmRpc zrpc.RpcClientConf
	// 后台基础服务 RPC配置
	OperatorBaseRpc zrpc.RpcClientConf
	// 钱包会员RPC配置
	OperatorWalletRpc zrpc.RpcClientConf
	// Redis配置
	RedisConfig RedisConfig
	// Kafka配置
	KafkaConfig KafkaConfig
	// Temporal配置
	TemporalInfo TemporalInfo
	// 是否启动活动引擎
	EnableActivityEngine bool

	// CheckIn 签到引擎运行时配置
	CheckIn CheckInEngineConfig

	// 是否启用任务引擎
	EnableTaskEngine bool
	TaskConfig       TaskConfig
}

// KafkaConfig Kafka配置
type KafkaConfig struct {
	ACLPrefix string   // Kafka ACL前缀
	Brokers   []string // Kafka brokers列表
	Username  string   // Kafka username
	Password  string   // Kafka password
	CaFile    string   // Kafka CA证书文件路径
}

type RedisConfig struct {
	Address  string
	Password string
	DB       int
}

// CheckInEngineConfig 签到引擎运行时配置（不影响活动业务配置）
type CheckInEngineConfig struct {
	// DayDurationSec 将"天"的时长缩短，仅用于开发/测试环境。
	// 0 或不填 = 自然日（86400 秒），生产默认。
	// 60 = 1 分钟当一天，3600 = 1 小时当一天。
	// 非 0 时 ForceResetDay 自动失效。
	DayDurationSec int64 `json:",optional"`
}

// TemporalInfo 配置
type TemporalInfo struct {
	Address   string `json:"address"`
	Namespace string `json:"namespace"`
}

type TaskConfig struct {
	RedisConf taskconfig.RedisConf
}

// IsDebug 判断是否为开发或测试模式
func (c Config) IsDebug() bool {
	return c.Mode == service.DevMode || c.Mode == service.TestMode
}
