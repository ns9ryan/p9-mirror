package svc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ergo.services/ergo/gen"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-game-order/ent"
	"oa.98ent.com/p9/operator-game-order/ent/migrate"
	_ "oa.98ent.com/p9/operator-game-order/ent/runtime"
	"oa.98ent.com/p9/operator-game-order/service/game_order/internal/kafkaclient"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/config"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/kafka"
	"oa.98ent.com/p9/operator-game-order/service/game_order/rpc/internal/order"
)

const topicCheckTimeout = 5 * time.Second // Topic 分区检查超时

// ServiceContext 游戏订单 RPC 服务上下文
type ServiceContext struct {
	Config config.Config // RPC 服务配置
	DB     *ent.Client   // Ent 数据库客户端

	KafkaProducer *kgo.Client // 游戏订单事件生产者

	OrderNode     gen.Node        // 游戏订单 Actor 运行时
	OrderRegistry *order.Registry // 订单 Actor 管理器
}

// NewServiceContext 创建游戏订单 RPC 服务上下文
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

	// 仅 RPC 负责建表和结构迁移
	if err := db.Schema.Create(
		ctx,                            // 启动上下文
		migrate.WithDropColumn(false),  // 禁止自动删除字段
		migrate.WithDropIndex(false),   // 禁止自动删除索引
		migrate.WithForeignKeys(false), // 不创建数据库外键约束
	); err != nil {
		return nil, errors.Join(fmt.Errorf("sync game order database schema: %w", err), db.Close())
	}

	// 创建 Kafka 生产者
	producer, err := kafka.NewProducer(c.KafkaConf)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("create game order Kafka producer: %w", err), db.Close())
	}

	// 核对订单事件 Topic 的分区数
	checkCtx, cancel := context.WithTimeout(ctx, topicCheckTimeout)
	err = kafkaclient.CheckTopicPartitions(checkCtx, producer, c.KafkaConf)
	cancel()

	if err != nil {
		producer.Close()
		return nil, errors.Join(fmt.Errorf("check game order Kafka topic: %w", err), db.Close())
	}

	// 启动订单 Actor 运行时
	orderNode, err := order.StartNode()
	if err != nil {
		producer.Close()
		return nil, errors.Join(fmt.Errorf("start game order Actor node: %w", err), db.Close())
	}

	// 所有订单 Actor 共用同一个发布器
	publisher := kafka.NewPublisher(producer)
	registry := order.NewRegistry(orderNode, publisher)

	return &ServiceContext{
		Config:        c,         // RPC 服务配置
		DB:            db,        // Ent 数据库客户端
		KafkaProducer: producer,  // 游戏订单事件生产者
		OrderNode:     orderNode, // 游戏订单 Actor 运行时
		OrderRegistry: registry,  // 订单 Actor 管理器
	}, nil
}

// Close 释放游戏订单 RPC 服务资源
func (s *ServiceContext) Close() error {
	// 等待 Actor 停止后再关闭生产者
	s.OrderNode.Stop()
	s.OrderNode.Wait()
	s.KafkaProducer.Close()

	// 关闭 Ent 数据库客户端
	if err := s.DB.Close(); err != nil {
		return fmt.Errorf("close game order database: %w", err)
	}

	return nil
}
