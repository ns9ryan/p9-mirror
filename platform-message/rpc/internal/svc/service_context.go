package svc

import (
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/common/audit"
	logpb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"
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
		LogCenterRpc: newAuditReporter(c.LogCenterRpc),  // 当前服务的操作日志上报客户端。
		NoticeWake:   make(chan struct{}, 1),            // 重复唤醒合并，不阻塞保存请求。
		Config:       c,                                 // RPC 服务配置。
		DB:           ent.NewClient(ent.Driver(driver)), // 共用一个 Ent 客户端和连接池。
	}
}

// WakeNotices 保存成功后提醒本实例发送；信号丢失由持久化时间和低频检查恢复。
func (s *ServiceContext) WakeNotices() {
	select {
	case s.NoticeWake <- struct{}{}:
	default:
	}
}

// newAuditReporter 复用团队日志SDK；不等待日志服务上线，缺配置或配置错误只停用审计。
func newAuditReporter(conf *zrpc.RpcClientConf) audit.Reporter {
	if conf == nil {
		return nil
	}
	clientConf := *conf        // 仅修改日志连接副本，不改变其他RPC的连接方式。
	clientConf.NonBlock = true // 日志服务离线不阻塞本服务启动；失败上报由audit.Change记录。
	zrpc.DontLogClientContentForMethod(logpb.LogCenter_ReportEvent_FullMethodName)
	transport, err := zrpc.NewClient(clientConf)
	if err != nil {
		logx.Errorw("日志客户端配置无效，审计未启用；服务继续运行", logx.Field("error", err))
		return nil
	}
	reporter, err := sdk.New(logpb.NewLogCenterClient(transport.Conn()), "platform-message", nil)
	if err != nil {
		_ = transport.Conn().Close()
		logx.Errorw("日志SDK初始化失败，审计未启用；服务继续运行", logx.Field("error", err))
		return nil
	}
	return reporter // 操作人和站点由SDK从当前可信请求上下文读取，不额外查询数据库。
}
