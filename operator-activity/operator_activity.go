package main

import (
	"flag"
	"fmt"

	taskserviceServer "oa.98ent.com/p9/operator-activity/internal/server/taskservice"
	promotion "oa.98ent.com/p9/operator-activity/modules/activity"
	"oa.98ent.com/p9/operator-activity/modules/activity/consumer"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository/seed"
	"oa.98ent.com/p9/operator-activity/modules/temporal"
	"oa.98ent.com/p9/operator-activity/modules/worker"

	"oa.98ent.com/p9/operator-activity/internal/config"
	activityserviceServer "oa.98ent.com/p9/operator-activity/internal/server/activityservice"
	pingserviceServer "oa.98ent.com/p9/operator-activity/internal/server/pingservice"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/queue"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	taskconfig "oa.98ent.com/p9/operator-activity/task/config"
	tasksvc "oa.98ent.com/p9/operator-activity/task/svc"

	"github.com/redis/go-redis/v9"
	"oa.98ent.com/p9/operator-activity/modules/activity/plugin/checkin"
)

var (
	configFile = flag.String("f", "etc/operator_activity.yaml", "the config file")
	seedData   = flag.Bool("seed", false, "seed promotion test data")
)

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)
	ctx := svc.NewServiceContext(c)
	// 签到"一天时长"动态 provider：dev 模式下从 Redis 读取，生产固定用 YAML 值
	ctx.CheckInDayDurSec = newCheckInDayDurSecProvider(c)
	defer ctx.DB.Close()
	// 加载测试数据
	if *seedData {
		if err := seed.Run(ctx.DB); err != nil {
			logx.Must(fmt.Errorf("seed failed: %w", err))
		}
		logx.Info("activity seed data loaded successfully")
	}

	// 是否启动活动引擎
	if c.EnableActivityEngine {
		// 初始化Temporal
		logx.Debugf("初始化 Temporal 客户端: address=%s namespace=%s", c.TemporalInfo.Address, c.TemporalInfo.Namespace)
		temporal.Init(c.TemporalInfo.Address, c.TemporalInfo.Namespace)

		// 初始化活动模块
		rt, err := promotion.InitWithOptions(ctx, promotion.InitOptions{
			RedisConfig: c.RedisConfig,
		})
		if err != nil {
			logx.Must(err)
		}
		ctx.ActivityRuntime = rt
		// 启动Kafka消费者
		var kqQueues []queue.MessageQueue
		if len(c.KafkaConfig.Brokers) > 0 {
			kqQueues = consumer.StartKq(rt.Scheduler, ctx)
			defer consumer.StopKq(kqQueues)
		}
		pluginCount := 0
		if rt.Scheduler != nil {
			pluginCount = len(rt.Scheduler.Plugins())
		}
		logx.Debugf("活动引擎初始化完成: plugins=%d consumers=%d", pluginCount, len(kqQueues))
		// 启动工作流worker
		go worker.NewWorkerManager(ctx).Start()
		// 启动定时任务
		// go schedule.CreateScheduleFromConfig()
		logx.Info("工作流worker启动成功")
	}

	if c.EnableTaskEngine {
		// 初始化任务服务上下文
		taskCtx := tasksvc.InitializeTaskServiceContext(taskconfig.Config{
			RpcServerConf: c.RpcServerConf,
			KafkaConfig: taskconfig.KafkaConfig{
				ACLPrefix: c.KafkaConfig.ACLPrefix,
				Brokers:   c.KafkaConfig.Brokers,
				Username:  c.KafkaConfig.Username,
				Password:  c.KafkaConfig.Password,
				CaFile:    c.KafkaConfig.CaFile,
			},
			RedisConf: taskconfig.RedisConf{
				Address:  c.TaskConfig.RedisConf.Address,
				Password: c.TaskConfig.RedisConf.Password,
				DB:       c.TaskConfig.RedisConf.DB,
			},
			OperatorBaseRpc:   c.OperatorBaseRpc,
			OperatorWalletRpc: c.OperatorWalletRpc,
			CrmRpc:            c.CrmRpc,
		}, ctx.DB, ctx.OperatorWalletRpc, ctx.MemberRpc)
		defer taskCtx.Close()
		ctx.RedisQueue = taskCtx.RedisQueue
		logx.Info("Task engine initialized successfully")
	}

	s := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		operatoractivityrpc.RegisterPingServiceServer(grpcServer, pingserviceServer.NewPingServiceServer(ctx))
		operatoractivityrpc.RegisterActivityServiceServer(grpcServer, activityserviceServer.NewActivityServiceServer(ctx))
		operatoractivityrpc.RegisterTaskServiceServer(grpcServer, taskserviceServer.NewTaskServiceServer(ctx))

		if c.Mode == service.DevMode || c.Mode == service.TestMode {
			reflection.Register(grpcServer)
		}
	})
	defer s.Stop()

	logx.Infof("Starting rpc server at %s...\n", c.ListenOn)
	s.Start()
}

// newCheckInDayDurSecProvider 创建签到"一天时长"动态读取函数。
// dev/test 模式下尝试连接 Redis，支持实时用 SET checkin:debug:day_duration_sec <秒数> 调整；
// 生产模式或 Redis 不可用时固定返回 YAML 配置值。
func newCheckInDayDurSecProvider(c config.Config) func() int64 {
	staticVal := c.CheckIn.DayDurationSec
	if !c.IsDebug() || c.RedisConfig.Address == "" {
		return func() int64 { return staticVal }
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:     c.RedisConfig.Address,
		Password: c.RedisConfig.Password,
		DB:       c.RedisConfig.DB,
	})
	return checkin.NewDayDurSecProvider(rdb, true, staticVal)
}
