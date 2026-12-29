package svc

import (
	"oa.98ent.com/p9/platform-admin-api/internal/config"
)

// ServiceContext 总网后台服务上下文
type ServiceContext struct {
	Config config.Config // 服务配置
}

// NewServiceContext 创建总网后台服务上下文
func NewServiceContext(c config.Config) *ServiceContext {
	return &ServiceContext{
		Config: c,
	}
}
