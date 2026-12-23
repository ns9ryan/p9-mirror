package svc

import (
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-message/rpc/ent"
	"oa.98ent.com/p9/platform-message/rpc/internal/config"
)

type ServiceContext struct {
	LogCenterRpc audit.Reporter // 统一操作审计；未配置时不改变原业务结果。
	Config       config.Config
	DB           *ent.Client   // 通知任务和分站投递记录。
	NoticeWake   chan struct{} // 仅提醒本进程检查，任务始终保存在数据库。
}

func NewServiceContext(c config.Config) *ServiceContext {
	// 检查数据库连接，失败时停止启动；不执行迁移或初始化数据。
	driver, err := c.DatabaseConf.NewDriver()
	logx.Must(err)

	return &ServiceContext{
		NoticeWake: make(chan struct{}, 1),            // 重复唤醒合并，不阻塞保存请求。
		Config:     c,                                 // RPC 服务配置。
		DB:         ent.NewClient(ent.Driver(driver)), // 共用一个 Ent 客户端和连接池。
	}
}

// WakeNotices 保存成功后提醒本实例发送；信号丢失由持久化时间和低频检查恢复。
func (s *ServiceContext) WakeNotices() {
	select {
	case s.NoticeWake <- struct{}{}:
	default:
	}
}
