package config

import (
	"time"

	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/log-center/secretconfig"
)

type Config struct {
	zrpc.RpcServerConf
	SecretsEtcd          secretconfig.EtcdConf `json:",optional"`
	SecretsEtcdEndpoints []string              `json:",optional"`
	SecretsEtcdKey       string                `json:",optional"`
	EventNodeID          int64
	Ingest               IngestConf              `json:",optional"`
	Reporting            ReportingConf           `json:",optional"`
	AuditQuery           AuditQueryConf          `json:",optional"`
	IntegrationRpc       *zrpc.RpcClientConf     `json:",optional"`
	Reporters            map[string]ReporterConf `json:",optional"`
}

type AuditQueryConf struct {
	StartupCheckTimeout time.Duration `json:",default=5s"`
	Enabled             bool          `json:",default=false"`
}

type ReporterConf struct {
	SiteCode string `json:",optional" yaml:"site_code"`
}

type ReportingConf struct {
	Enabled    bool   `json:",default=false"`
	SigningKey string `json:",optional"`
}
