// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package svc

import (
	"oa.98ent.com/p9/platform-admin-api/internal/config"
)

type ServiceContext struct {
	Config config.Config
}

func NewServiceContext(c config.Config) *ServiceContext {
	return &ServiceContext{
		Config: c,
	}
}
