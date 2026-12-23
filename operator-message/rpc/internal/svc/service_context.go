package svc

import (
	"context"
	"sync"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/operator-message/pkg/noticeevent"
	"oa.98ent.com/p9/operator-message/rpc/ent"
	_ "oa.98ent.com/p9/operator-message/rpc/ent/runtime"
	"oa.98ent.com/p9/operator-message/rpc/internal/config"
	"oa.98ent.com/p9/operator-message/rpc/internal/membermqtt"
	"oa.98ent.com/p9/operator-message/rpc/internal/membersender"
)

type ServiceContext struct {
	LogCenterRpc audit.Reporter     // 统一操作审计；未配置时不改变原业务结果。
	Config       config.Config      // 当前RPC和接收身份配置。
	DB           *ent.Client        // 只操作本服务官方通知、管理员状态、会员通知及接收关系表。
	Events       *redis.Client      // 可选实时提醒，不作为RPC启动条件。
	MemberWake   chan struct{}      // 保存成功后合并唤醒本实例，不承载通知正文。
	MemberMQTT   *membermqtt.Client // 会员提醒发布客户端，后台连接不作为RPC监听条件。
}

func NewServiceContext(c config.Config) *ServiceContext {
	// 最多等待5秒检查分站库；错误停止本服务，迁移在入口单独执行。
	driver, err := c.DatabaseConf.NewDriver()
	logx.Must(err)
	// 仅校验并构造可选MQTT客户端；配置无效只禁用会员提醒，不等待Broker或改变原数据库初始化。
	mqttClient, err := membermqtt.New(c.MemberMQTT)
	if err != nil {
		logx.Errorw("会员MQTT配置无效，提醒连接未启用；RPC继续启动", logx.Field("error", err))
	}
	return &ServiceContext{
		MemberWake: make(chan struct{}, 1),               // 信号不是任务存储，崩溃后按数据库恢复。
		Config:     c,                                    // 保存已加载配置。
		DB:         ent.NewClient(ent.Driver(driver)),    // 复用一套连接池，不自动初始化业务数据。
		Events:     noticeevent.NewClient(c.NoticeRedis), // 不连接等待或写业务数据。
		MemberMQTT: mqttClient,                           // 尚未连接；由入口在原迁移之后启动后台。
	}
}

// StartMemberMQTT 后台连接Broker，并按独立MemberSender开关扫描会员提醒；两项故障均不阻塞RPC。
func (s *ServiceContext) StartMemberMQTT() func() {
	if s.MemberMQTT == nil {
		if s.Config.MemberSender.Enabled {
			logx.Error("会员发送后台未启动：MQTT未启用或配置无效，已保存通知保持原状态")
		}
		return func() {}
	}
	sender, err := membersender.New(s.DB, s.MemberMQTT, s.Config.MemberSender, s.MemberWake) // 只构造，不在此查询或发布。
	if err != nil {
		logx.Errorw("会员发送后台配置无效，已停用扫描；MQTT和RPC继续运行", logx.Field("error", err))
	}
	ctx, cancel := context.WithCancel(context.Background()) // 只控制会员连接和发送，不取消原RPC请求或数据库。
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		s.MemberMQTT.Run(ctx) // 重连按配置限次，成功后清零；耗尽仅停重连，不阻塞RPC监听。
	}()
	if sender != nil {
		workers.Add(1)
		go func() {
			defer workers.Done()
			sender.Run(ctx) // 实际扫描本服务接收表，按发送时间、有效期及原次数发布提醒并更新结果。
		}()
	}
	return sync.OnceFunc(func() {
		cancel()       // 退出时取消扫描、发布和连接重试；已提交记录保留，未完成租约到期后可恢复。
		workers.Wait() // 等待两个后台清理，避免关闭数据库后继续写入；重复调用只执行一次。
	})
}

// WakeMemberNotices 保存成功后触发检查，重复调用合并，不阻塞请求或重置重试次数。
func (s *ServiceContext) WakeMemberNotices() {
	select {
	case s.MemberWake <- struct{}{}:
	default:
	}
}
