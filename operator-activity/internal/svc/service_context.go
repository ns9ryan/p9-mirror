package svc

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"oa.98ent.com/p9/common/audit"
	walletmemberservice "oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/client/memberwallet"

	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/migrate"
	_ "oa.98ent.com/p9/operator-activity/ent/runtime"
	"oa.98ent.com/p9/operator-activity/internal/config"
	"oa.98ent.com/p9/operator-activity/modules/activity/plugin"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	taskqueue "oa.98ent.com/p9/operator-activity/task/queue"
	"oa.98ent.com/p9/operator-base/rpc/client/operatorservice"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/client/member"
	depositserv "oa.98ent.com/p9/operator-crm/service/crm/rpc/client/memberdepositorderservice"
	turnoverserv "oa.98ent.com/p9/operator-crm/service/crm/rpc/client/turnoverservice"
)

// ActivityRuntime 活动引擎运行时。未启动引擎时为空。
type ActivityRuntime interface {
	PipelineFactory(activityType types.ActivityType) plugin.PipelineFactory
}

type ServiceContext struct {
	ServiceName       string
	Config            config.Config
	DB                *ent.Client                           // Ent数据库客户端
	MemberRpc         member.Member                         // 会员管理RPC
	DepositRpc        depositserv.MemberDepositOrderService // 充值订单管理RPC
	TurnoverRpc       turnoverserv.TurnoverService          // 流水管理RPC
	OperatorBaseRpc   operatorservice.OperatorService       // 分站基础RPC
	OperatorWalletRpc walletmemberservice.MemberWallet      // 钱包会员RPC
	RedisQueue        *taskqueue.RedisQueue                 // Redis队列
	ActivityRuntime   ActivityRuntime                       // 活动引擎，未启用时为 nil
	Publisher         *repository.KafkaPublisher
	CheckInDayDurSec  func() int64 // 签到"一天时长"动态读取；dev 模式下支持 Redis 实时调整
	LogCenterRpc      audit.Reporter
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
	// 创建业务RPC客户端
	crmClient := zrpc.MustNewClient(c.CrmRpc)
	// 创建分站基础RPC客户端
	baseClient := zrpc.MustNewClient(c.OperatorBaseRpc)
	// 钱包会员RPC客户端
	memberWalletClient := zrpc.MustNewClient(c.OperatorWalletRpc)
	// 日志中心RPC客户端
	logCenterClient := newLogCenterClient(c.LogCenterRpc)

	logx.Must(db.Schema.Create(
		context.Background(),
		migrate.WithDropIndex(true),
		migrate.WithDropColumn(true),
		migrate.WithForeignKeys(false),
	))

	return &ServiceContext{
		LogCenterRpc:    logCenterClient,
		Config:          c,
		DB:              db,
		ServiceName:     c.Name,
		MemberRpc:       member.NewMember(crmClient),
		DepositRpc:      depositserv.NewMemberDepositOrderService(crmClient),
		TurnoverRpc:     turnoverserv.NewTurnoverService(crmClient),
		OperatorBaseRpc: operatorservice.NewOperatorService(baseClient),
		Publisher: repository.NewKafkaPublisher(
			c.KafkaConfig.Brokers,
			c.KafkaConfig.Username,
			c.KafkaConfig.Password,
			c.KafkaConfig.CaFile,
		),
		OperatorWalletRpc: walletmemberservice.NewMemberWallet(memberWalletClient),
	}
}
