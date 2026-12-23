// 本文件负责 RPC 服务配置和外部依赖配置。
package config

import (
	"time"

	"github.com/zeromicro/go-zero/zrpc"
)

// Config 从 RPC YAML 加载服务注册、审计存储和上报配置。
type Config struct {
	zrpc.RpcServerConf

	// EventNodeID 在共享事件 ID 空间的发号实例间必须唯一。
	EventNodeID    int64
	Ingest         IngestConf          `json:",optional"`
	Reporting      ReportingConf       `json:",optional"`
	AuditQuery     AuditQueryConf      `json:",optional"`
	IntegrationRpc *zrpc.RpcClientConf `json:",optional"`

	// 上报凭据沿用 YAML 顶层键名，独立于服务注册使用的 Etcd 配置。
	SigningKey string                  `json:"signing_key,optional"`
	Reporters  map[string]ReporterConf `json:"reporters,optional"`
}

// AuditQueryConf 控制查询入口和启动检查超时。
type AuditQueryConf struct {
	StartupCheckTimeout time.Duration `json:",default=5s"`
	Enabled             bool          `json:",default=false"`
}

// ReporterConf 限制单个上报来源的站点范围。SiteCode 为空时不限定站点。
type ReporterConf struct {
	SiteCode string `json:"site_code,optional"`
}

// ReportingConf 控制上报入口及后台摄取任务是否启用。
type ReportingConf struct {
	Enabled bool `json:",default=false"`
}
