// 本文件负责初始化总站基础数据的审计上报客户端。
package svc

import (
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/common/audit"
	logpb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"
)

// openAuditReporter 创建共享的同步审计上报客户端。
// 未配置或初始化失败时返回 nil，业务服务仍可启动。
func openAuditReporter(conf *zrpc.RpcClientConf) audit.Reporter {
	if conf == nil {
		return nil
	}

	// 复制配置后启用非阻塞建连，服务启动无需等待 Log Center 就绪。
	cfg := *conf
	cfg.NonBlock = true
	client, err := zrpc.NewClient(cfg)
	if err != nil {
		logx.Errorf("Log Center audit disabled: client initialization failed: %v", err)
		return nil
	}

	conn := client.Conn()
	reporter, err := sdk.New(logpb.NewLogCenterClient(conn), "platform-base", nil)
	if err != nil {
		_ = conn.Close()
		logx.Errorf("Log Center audit disabled: reporter initialization failed: %v", err)
		return nil
	}
	return reporter
}
