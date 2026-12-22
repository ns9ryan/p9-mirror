package svc

import (
	"context"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"

	corequeue "github.com/zeromicro/go-zero/core/queue"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/migrate"
	_ "oa.98ent.com/p9/operator-activity/ent/runtime"
	"oa.98ent.com/p9/operator-activity/task/config"
	"oa.98ent.com/p9/operator-activity/task/kafka"
	"oa.98ent.com/p9/operator-activity/task/queue"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/member"
	walletmemberservice "oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/client/memberwallet"
)

type ServiceContext struct {
	Config     config.Config
	DB         *ent.Client       // Ent数据库客户端
	RedisQueue *queue.RedisQueue // Redis队列

	// Kafka消费者（全局唯一）
	KafkaQueueMessages []corequeue.MessageQueue // Kafka消费者（订阅所有分站的topics）

	// Redis客户端（全局共享）
	RedisClient *redis.Client // Redis客户端

	// 钱包会员服务 RPC 客户端
	MemberWalletRpc walletmemberservice.MemberWallet

	// 运营会员服务 RPC 客户端
	OperatorMemberRpc member.Member
}

func NewServiceContext(c config.Config) *ServiceContext {
	driver, err := c.DatabaseConf.NewDriver()
	logx.Must(err)

	entOpts := []ent.Option{
		ent.Log(logx.Info),
		ent.Driver(driver),
	}
	if c.IsDebug() {
		entOpts = append(entOpts, ent.Debug())
	}

	db := ent.NewClient(entOpts...)

	logx.Must(db.Schema.Create(
		context.Background(),
		migrate.WithDropIndex(true),
		migrate.WithDropColumn(true),
		migrate.WithForeignKeys(false),
	))

	operatorWalletClient := zrpc.MustNewClient(c.OperatorWalletRpc)
	OperatorWalletRpc := walletmemberservice.NewMemberWallet(operatorWalletClient)
	crmClient := zrpc.MustNewClient(c.CrmRpc)
	operatorMemberRpc := member.NewMember(crmClient)

	return InitializeTaskServiceContext(c, db, OperatorWalletRpc, operatorMemberRpc)
}

// Close 关闭服务上下文中的所有资源
func (sc *ServiceContext) Close() error {
	var err error

	// 关闭全局 Kafka Consumer（全局唯一）
	if sc.KafkaQueueMessages != nil {
		kafka.StopKq(sc.KafkaQueueMessages)
	}

	time.Sleep(2 * time.Second) // 等待最后一笔kafka消费结束，确保消息处理完成。不怕重复消费，有幂等性保障

	return err
}

func InitializeTaskServiceContext(c config.Config, db *ent.Client, memberWalletRpc walletmemberservice.MemberWallet, operatorMemberRpc member.Member) *ServiceContext {
	ctx := context.Background()
	redisCfg := c.RedisConf
	redisClient := redis.NewClient(&redis.Options{
		Addr:     redisCfg.Address,
		Password: redisCfg.Password,
		DB:       redisCfg.DB,
	})
	// 测试连接
	if err := redisClient.Ping(ctx).Err(); err != nil {
		logx.Errorf("连接Redis失败: %v", err)
	} else {
		logx.Info("连接任务Redis成功")
	}

	operatorBaseClient := zrpc.MustNewClient(c.OperatorBaseRpc)
	// 初始化所有分站的默认任务配置
	config.InitializeAllDefaultConfigs(ctx, db, operatorBaseClient)
	redisQueue := queue.NewRedisQueue(ctx, redisClient, db, c.Name)
	// 为该 opcode 创建独立的 Queue Consumer
	queueConsumer := queue.NewQueueConsumer(ctx, redisQueue, db, memberWalletRpc, operatorMemberRpc, 1*time.Second)

	queueConsumer.Start(ctx)
	// 创建全局唯一的 Kafka Consumer（订阅所有分站的 topics）
	kafkaQueueMessages := kafka.StartKq(
		ctx,
		redisQueue,
		c.KafkaConfig,
	)

	// 启动定时打印指标（每 120 秒打印一次）
	queue.PrintMetricsPeriodicly(120 * time.Second)
	return &ServiceContext{
		Config:             c,
		DB:                 db,
		KafkaQueueMessages: kafkaQueueMessages,
		RedisClient:        redisClient,
		RedisQueue:         redisQueue,
		MemberWalletRpc:    memberWalletRpc,
		OperatorMemberRpc:  operatorMemberRpc,
	}
}

func StopTaskServiceContext(sc *ServiceContext) error {
	var err error

	if sc.RedisClient != nil {
		err = sc.RedisClient.Close()
		logx.Info("Redis Client closed")
	}

	// if sc.DB != nil {
	// 	err = sc.DB.Close()
	// 	logx.Info("Database closed")
	// }

	return err
}
