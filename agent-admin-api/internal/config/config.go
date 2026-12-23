// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package config

import (
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
	"oa.98ent.com/p9/common/i18n"
)

type Config struct {
	rest.RestConf
	// 分站Core RPC配置
	OperatorCoreRpc zrpc.RpcClientConf
	// 后台CRM RPC配置
	CrmRpc zrpc.RpcClientConf
	// 审计日志 RPC配置
	LogCenterRpc zrpc.RpcClientConf
	// 国际化配置
	I18n i18n.Config
	// 会员钱包RPC配置
	MemberWalletRpc zrpc.RpcClientConf
	// 后台基础服务 RPC配置
	OperatorBaseRpc zrpc.RpcClientConf
}

// HasLogCenter 判断是否配置了审计日志 RPC，未配置时审计相关接口返回空数据
func (c Config) HasLogCenter() bool {
	rpcConf := c.LogCenterRpc
	if len(rpcConf.Endpoints) > 0 || rpcConf.Target != "" {
		return true
	}
	return len(rpcConf.Etcd.Hosts) > 0 && rpcConf.Etcd.Key != ""
}

// IsDebug 是否为调试模式
func (c *Config) IsDebug() bool {
	return c.Mode == service.DevMode || c.Mode == service.TestMode
}

// IsDev 是否为开发模式
func (c *Config) IsDev() bool {
	return c.Mode == service.DevMode
}
