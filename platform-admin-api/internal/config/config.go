package config

import (
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
)

// Config 总网后台 API 服务配置
type Config struct {
	rest.RestConf
}

// IsDebug 是否为调试模式
func (c *Config) IsDebug() bool {
	return c.Mode == service.DevMode || c.Mode == service.TestMode
}

// IsDev 是否为开发模式
func (c *Config) IsDev() bool {
	return c.Mode == service.DevMode
}
