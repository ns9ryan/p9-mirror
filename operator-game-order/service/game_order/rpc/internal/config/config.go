package config

import (
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/operator-game-order/pkg/database"
	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
)

// Config 游戏订单 RPC 服务配置
type Config struct {
	zrpc.RpcServerConf

	DatabaseConf database.DatabaseConf // 数据库配置
	KafkaConf    kafkaclient.Config    // Kafka 公共配置
}

// IsDebug 判断是否为开发或测试模式
func (c Config) IsDebug() bool {
	return c.Mode == service.DevMode || c.Mode == service.TestMode
}
