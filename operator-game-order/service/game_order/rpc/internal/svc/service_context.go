package svc

import (
	"context"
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

// ServiceContext 游戏订单RPC服务上下文
type ServiceContext struct {
	Config config.Config // RPC服务配置
	DB     *ent.Client   // Ent数据库客户端

	KafkaProducer *kgo.Client // 游戏订单事件生产者

	OrderNode     gen.Node        // 游戏订单Actor运行时
	OrderRegistry *order.Registry // 订单Actor管理器
}

// NewServiceContext 创建游戏订单RPC服务上下文
func NewServiceContext(c config.Config) (*ServiceContext, error) {
	// 创建数据库驱动
	driver, err := c.DatabaseConf.NewDriver()
	if err != nil {
		return nil, fmt.Errorf("create game order database driver: %w", err)
	}

	// 创建Ent客户端配置
	entOpts := []ent.Option{
		ent.Log(logx.Info), // 使用go-zero日志输出SQL
		ent.Driver(driver), // 设置数据库驱动
	}

	// 开发和测试环境开启SQL调试
	if c.IsDebug() {
		entOpts = append(entOpts, ent.Debug())
	}

	// 创建Ent数据库客户端
	db := ent.NewClient(entOpts...)

	// 启动时同步数据库结构
	if err := db.Schema.Create(
		context.Background(),
		migrate.WithDropColumn(false),  // 禁止自动删除字段
		migrate.WithDropIndex(false),   // 禁止自动删除索引
		migrate.WithForeignKeys(false), // 不创建数据库外键约束
	); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sync game order database schema: %w", err)
	}

	// 创建Kafka生产者
	producer, err := kafka.NewProducer(c.KafkaConf)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create game order kafka producer: %w", err)
	}

	// 启动 Actor 前核对订单事件 Topic 的分区数
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err = kafkaclient.CheckTopicPartitions(ctx, producer, c.KafkaConf)
	cancel()

	if err != nil {
		producer.Close()
		_ = db.Close()
		return nil, fmt.Errorf("check game order kafka topic: %w", err)
	}

	// 所有订单 Actor 共用同一个发布器
	publisher := kafka.NewPublisher(producer)

	// 启动游戏订单Actor运行时
	orderNode, err := order.StartNode()
	if err != nil {
		producer.Close()
		_ = db.Close()
		return nil, fmt.Errorf("start game order actor node: %w", err)
	}

	registry := order.NewRegistry(orderNode, publisher)

	return &ServiceContext{
		Config:        c,         // RPC服务配置
		DB:            db,        // Ent数据库客户端
		KafkaProducer: producer,  // 游戏订单事件生产者
		OrderNode:     orderNode, // 游戏订单Actor运行时
		OrderRegistry: registry,  // 订单Actor管理器
	}, nil
}

// Close 释放服务资源
func (s *ServiceContext) Close() error {
	// 停止Actor运行时
	s.OrderNode.Stop()
	s.OrderNode.Wait()

	// 关闭Kafka生产者
	s.KafkaProducer.Close()

	// 关闭数据库连接
	if err := s.DB.Close(); err != nil {
		return fmt.Errorf("close game order database: %w", err)
	}

	return nil
}
