package config

import (
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/operator-game-order/pkg/database"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/kafka"
)

// Config 游戏订单RPC服务配置
type Config struct {
	zrpc.RpcServerConf

	DatabaseConf database.DatabaseConf // 数据库配置
	KafkaConf    kafka.Config          // Kafka配置
}

// IsDebug 判断是否为开发或测试模式
func (c Config) IsDebug() bool {
	return c.Mode == service.DevMode || c.Mode == service.TestMode
}
