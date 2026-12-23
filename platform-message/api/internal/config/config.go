// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package config

import (
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/platform-message/api/internal/catalog"
)

type Config struct {
	rest.RestConf

	PlatformMessageRpc  zrpc.RpcClientConf
	CoreRpc             zrpc.RpcClientConf // 总站登录身份和接口权限校验。
	PlatformOperatorRpc zrpc.RpcClientConf // 总站分站资料查询。
	CatalogRegister     catalog.Config     `json:",optional"` // 权限目录登记次数及间隔。
}
