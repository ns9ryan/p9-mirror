package svc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-game-order/ent"
	_ "oa.98ent.com/p9/operator-game-order/ent/runtime"
	"oa.98ent.com/p9/operator-game-order/service/game_order/consumer/internal/config"
	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
)

const topicCheckTimeout = 5 * time.Second // Topic 分区检查超时

// ServiceContext 游戏订单 Consumer 服务上下文
type ServiceContext struct {
	Config config.Config // Consumer 服务配置
	DB     *ent.Client   // Ent 数据库客户端

	KafkaClient *kgo.Client // Kafka 客户端
}

// NewServiceContext 创建游戏订单 Consumer 服务上下文
func NewServiceContext(ctx context.Context, c config.Config) (*ServiceContext, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// 创建数据库驱动
	driver, err := c.DatabaseConf.NewDriver()
	if err != nil {
		return nil, fmt.Errorf("create game order database driver: %w", err)
	}

	// 创建 Ent 客户端配置
	entOpts := []ent.Option{
		ent.Log(logx.Info), // 使用 go-zero 日志输出 SQL
		ent.Driver(driver), // 设置数据库驱动
	}

	// 开发和测试环境开启 SQL 调试
	if c.IsDebug() {
		entOpts = append(entOpts, ent.Debug())
	}

	// 创建 Ent 数据库客户端
	db := ent.NewClient(entOpts...)
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, db.Close())
	}

	// 当前仅查询 Kafka 元数据, 暂不订阅订单事件
	client, err := kafkaclient.NewClient(
		c.KafkaConf,          // Kafka 公共配置
		kgo.ClientID(c.Name), // Consumer 客户端标识
	)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("create game order Kafka client: %w", err), db.Close())
	}

	// 核对订单事件 Topic 的分区数
	checkCtx, cancel := context.WithTimeout(ctx, topicCheckTimeout)
	err = kafkaclient.CheckTopicPartitions(checkCtx, client, c.KafkaConf)
	cancel()

	if err != nil {
		client.Close()
		return nil, errors.Join(fmt.Errorf("check game order Kafka topic: %w", err), db.Close())
	}

	return &ServiceContext{
		Config:      c,      // Consumer 服务配置
		DB:          db,     // Ent 数据库客户端
		KafkaClient: client, // Kafka 客户端
	}, nil
}

// Close 释放游戏订单 Consumer 服务资源
func (s *ServiceContext) Close() error {
	// 关闭 Kafka 客户端
	s.KafkaClient.Close()

	// 关闭 Ent 数据库客户端
	if err := s.DB.Close(); err != nil {
		return fmt.Errorf("close game order database: %w", err)
	}

	return nil
}
